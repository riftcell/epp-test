# Architecture

## 4-Layer Design

The framework is organized into four horizontal layers. Each layer depends only on the layer below it; upper layers are swappable without touching lower ones.

```text
+----------------------------------------------------------+
|                     YAML Scenarios                       |
|  scenarios/conformance/*.yaml                            |
|  domain_lifecycle, contact_lifecycle, host_lifecycle,    |
|  poll_lifecycle, denic_rri, negative_tests, ...          |
+----------------------------------------------------------+
              |  pkg/runner.RunScenario / RunMatrix / RunDir
              v
+----------------------------------------------------------+
|                  Registrar Interface                     |
|  pkg/registrar.Registrar                                 |
|  DomainManager | ContactManager | HostManager | Poller   |
|  Login | Logout | Ping | Name                            |
+----------------------------------------------------------+
              |  implemented by
              v
+----------------------------------------------------------+
|                      Adapters                            |
|  pkg/registrar/epp/  GenericEPPAdapter                   |
|    - InternetXAdapter (embed, nil hooks)                 |
|    - NiCATAdapter     (embed, OnBuildContactCreate hook) |
|    - EURidAdapter     (embed, 3 extension hooks)         |
|  pkg/registrar/rri/  RRIAdapter                          |
|    - DENICAdapter     (embed RRIAdapter)                 |
+----------------------------------------------------------+
              |  dial + send frames
              v
+----------------------------------------------------------+
|               Servers (mock or real)                     |
|  pkg/mock/epp.MockEPPServer  — unit tests (in-process)   |
|  pkg/mock/rri.MockRRIServer  — unit tests (in-process)   |
|  OT&E / sandbox endpoints    — integration tests         |
+----------------------------------------------------------+
```

## Layer Descriptions

**YAML Scenarios** are declarative test programs. Each `.yaml` file in `scenarios/conformance/` defines a sequence of steps (operations and expectations), a matrix of registrars to run against, and optional per-registrar parameter overrides. Writing a test means writing YAML — no Go code unless you need a custom assertion.

**Registrar Interface** (`pkg/registrar`) is the shared contract. It is the only thing the scenario runner (`pkg/runner`) knows about. Every method carries `context.Context` as the first argument for timeout and cancellation. The interface is split into composable sub-interfaces (`DomainManager`, `ContactManager`, `HostManager`, `Poller`) so callers can depend on just the subset they need.

**Adapters** translate `Registrar` method calls into wire-format commands. `GenericEPPAdapter` handles RFC 5730–5734 XML framing, TLS connection management, reconnection, and login/logout. Per-registrar adapters (`InternetXAdapter`, `NiCATAdapter`, `EURidAdapter`) embed `GenericEPPAdapter` and wire in extension-specific hooks without re-implementing core EPP logic. `RRIAdapter` handles DENIC's text-based TCP protocol (not XML); `DENICAdapter` embeds it. All adapters satisfy the same `Registrar` interface — the runner treats them identically.

**Servers** are where commands land. In unit tests the adapters dial in-process mock servers (`pkg/mock/epp`, `pkg/mock/rri`) that listen on `127.0.0.1:0` (OS-assigned port) and replay scripted responses from a channel. In integration tests the adapters connect to real OT&E endpoints. No test code changes — only the `RegistrarConfig` (host/port/credentials) changes.

## How to add a new registrar

Adding support for a new EPP-based registrar takes four steps.

**Step 1: Create a package with an adapter type that embeds `GenericEPPAdapter`.**

```go
// pkg/registrar/acme/adapter.go

package acme

import (
    "fmt"

    nbioxml "github.com/riftcell/epp-test/internal/xmlns"

    "github.com/riftcell/epp-test/pkg/config"
    "github.com/riftcell/epp-test/pkg/registrar"
    epp "github.com/riftcell/epp-test/pkg/registrar/epp"
)

// AcmeAdapter implements the Registrar interface for the Acme EPP registry.
// It embeds GenericEPPAdapter; all standard EPP operations are inherited.
type AcmeAdapter struct {
    *epp.GenericEPPAdapter
}

// Compile-time assertion: AcmeAdapter must satisfy registrar.Registrar.
var _ registrar.Registrar = (*AcmeAdapter)(nil)
```

**Step 2: Write a constructor that passes the registrar's name and configures extension hooks.**

```go
func NewAcmeAdapter(cfg config.RegistrarConfig, opts ...epp.Option) (*AcmeAdapter, error) {
    g, err := epp.NewGenericEPPAdapter("acme", cfg, opts...)
    if err != nil {
        return nil, fmt.Errorf("acme adapter: %w", err)
    }

    // Wire Acme-specific extension hooks (if any).
    // Leave hooks nil if the registrar uses no proprietary extensions.
    g.OnBuildDomainCreate = buildDomainCreateExt
    return &AcmeAdapter{g}, nil
}

// buildDomainCreateExt writes Acme's <extension> children for domain:create.
func buildDomainCreateExt(req registrar.DomainCreateRequest, enc *nbioxml.Encoder) {
    // Encode extension elements with enc; see pkg/registrar/eurid/adapter.go.
}
```

**Step 3: Use the canonical name consistently.** The name passed to `NewGenericEPPAdapter` (`"acme"`) is what the embedded `Name()` returns. It must match the registrar key in `epp-test.yaml` and the `matrix:` entries in scenario files. No `Name()` method of your own is needed.

**Step 4: Add the new registrar key to `config/config.go` explicit `BindEnv` calls.**

In `Load()`, add `"acme"` to the `[]string{"internetx", "nicat", "eurid", "denic"}` slice so environment variable overrides (`EPP_REGISTRARS_ACME_PASSWORD`) work in CI.

After these four steps, add `acme` to your `epp-test.yaml`, run `go test -tags unit ./...` to confirm the compile-time assertion passes, then write a scenario with `matrix: [acme]` and run it against the OT&E endpoint.

**Seed, reset and admin control (mock-epp-server).** `internal/eppsim/seed` parses seed files (strict YAML, shared offset grammar) and exports a masked snapshot in the same schema. `internal/eppsim/store` gains `Load` (policy-free bulk load), `Snapshot` (read-only, no lazy expiry) and `Reset` (in-place restore, stable registry pointer). The `eppsim` control API (`NewServer`, `Reset`, `ResetWithSeed`, clock, enqueue, server status, `State`) is the single entry point shared by the HTTP admin package `internal/eppsim/admin` (bearer auth, loopback-or-token bind rule) and by the in-process `SimServer` in `pkg/mock/epp`. Lock order, outermost first: `resetMu -> cmdMu -> s.mu -> regMu -> Registry.mu`. See [how-to-seed-and-reset.md](how-to-seed-and-reset.md).

**Response fixtures and precedence (mock-epp-server).** `internal/eppsim/fixture` loads, lints, matches and renders fixtures; it is pure and does not import `eppsim`. `eppsim` hooks it into the pipeline. The precedence is `fault -> fixture -> replay -> profile -> core`. The stateful order is: input guards, fault preOp (delay/disconnect), session and services guards, check limits, fault mismatch, fixtures, then the poll/object core. hello, login and logout are core-owned and never reach fixtures. Occurrence and sequence counters are kept per fixture per state scope; the fixture counter mutex is a leaf lock and is never held together with another lock. Reset zeroes the counters inside `resetLocked`. `internal/eppsim/replay` compiles a `pkg/epp/record` recording into a fixture Set that `fixture.Combine` appends after user fixtures, so counters, Reset and first-match precedence are shared. `pkg/epp/record` is a public leaf (stdlib, yaml.v3, internal/eppsim/command) used by the importer, the adapter tap and the mock self-tap. See [how-to-fixtures.md](how-to-fixtures.md) and [how-to-record-replay.md](how-to-record-replay.md).

**Templates to copy from:** `pkg/registrar/internetx/adapter.go` (no hooks, thinnest possible adapter), `pkg/registrar/nicat/adapter.go` (single hook), `pkg/registrar/eurid/adapter.go` (three hooks covering five extension namespaces).

## Mock EPP server (simulator)

`cmd/mock-epp-server` is a thin CLI over `internal/eppsim`, the stateful EPP simulator. Flags and env vars are in [config-reference.md](config-reference.md#mock-epp-server-flags-and-environment).

Package layout of `internal/eppsim`:

- `internal/eppsim` (root): TCP/TLS server, frame loop, session state machine, stateful and stateless serving, limits, scopes, poll queue, self-tap (`tap.go`).
- `internal/eppsim/command`: command parsing by namespace URI, vocabulary and extension parsing.
- `internal/eppsim/result`: EPP result codes and response rendering.
- `internal/eppsim/store`: in-memory registry (domains, contacts, hosts, transfers, RGP).
- `internal/eppsim/simtime`: virtual clock (frozen or running).
- `internal/eppsim/seed`: YAML seed loader, restored by reset.
- `internal/eppsim/fixture`: response fixtures: load, lint, match, render, counters, combine.
- `internal/eppsim/replay`: compiles a `pkg/epp/record` recording into fixtures.
- `internal/eppsim/profile`: registry profiles (nicat, internetx, eurid, generic).
- `internal/eppsim/admin`: opt-in HTTP admin listener.
- `internal/eppsim/proxy`: recording proxy to an upstream registry.

**Response pipeline.** `fault -> fixture -> replay -> profile -> core`:

1. fault: injected delays, disconnects, login faults, malformed frames and mismatch responses (`pkg/fault`).
2. fixture: first matching user fixture (`-fixtures`, one YAML file) supplies the response.
3. replay: a recording (`-replay`) compiled to fixtures and appended after user fixtures; with `-replay-strict` an unmatched command gets 2400.
4. profile: registry-specific hooks and rules (see [Registry profiles](#registry-profiles)).
5. core: the generic stateful RFC 5730-5734 behaviour.

Input guards run first: DOCTYPE, processing instructions and nesting deeper than 64 get 2001. hello, login and logout are core-owned and never reach fixtures.

**Modes and scopes.** Stateful mode (default) runs the session state machine and a registry store; stateless mode (`-mode stateless`) recognises commands by namespace URI and always succeeds. State scope is `global` (one registry), `registrar` (one per login ID) or `connection` (one per connection, discarded on close).

**Admin listener.** With `-admin-addr` set, an HTTP server exposes `GET /healthz` (open) and bearer-token routes `POST /reset`, `POST /clock/advance`, `POST /clock/set`, `GET /state`, `GET /info`, `POST /poll/enqueue`, `POST /status`, `POST /settle`, `GET /sessions`, `PUT /auth/{clID}` and `POST /reset?registrar=`. The listener starts in every configuration; a route that needs a registry answers 409 in stateless mode. There is no listener by default. See [SECURITY.md](../SECURITY.md).

**Recording proxy.** `-upstream` together with `-record` runs the server as a proxy to a fixed upstream (verified TLS, optional client certificate); the session is recorded in redacted form. `-record` alone is the self-tap that records exchanges the mock itself serves. See [how-to-record-replay.md](how-to-record-replay.md).

**Log contract.** The first log line is byte-stable: `mock-epp-server listening on <addr> (TLS, no client auth)`; clients and the Testcontainers module wait for the `mock-epp-server listening on` prefix. A later line, `mock-epp-server: version=<version>`, reports the build version.

## Registry profiles

Registry profiles live in `internal/eppsim/profile`: Go hooks, embedded YAML data and an evidence ledger per profile (see [profiles/README.md](profiles/README.md)). They sit between fixtures and the core (`fault -> fixture -> replay -> profile -> core`). The core exposes narrow seams for them:

- offered extension URIs and the greeting `svID` in `session.go` (the offered set is also what `-strict-services` checks);
- `PreContactCreate`, `PreContactUpdate` and `ContactInfoExt` in `serve_contact.go`;
- `DomainCheckExt` in `serve_objects.go`;
- store options `TransferImmediate` and `AuthInfoTTL`.

A profile that needs deeper changes gets a new hook, never a fork of the core. The adapters are checked against the profiles by self-consistency tests in `pkg/registrar/*/profile_consistency_test.go`; these show that the adapter and the documentation-based profile agree, not that the real registry accepts the traffic.

## Key Design Decisions

- **`internal/xmlns` instead of `encoding/xml`** — XML marshalling uses the internal copy in `internal/xmlns` (a copy of nbio/xml, see `internal/xmlns/UPSTREAM`) because stdlib `encoding/xml` drops EPP namespace prefixes (see `internal/xmlns/SPIKE.md`). See [Go issue #48821](https://github.com/golang/go/issues/48821).
- **EPP frame length includes the 4-byte header** — RFC 5734 specifies that the length field counts itself. A 100-byte payload requires a header value of 104. This off-by-four error is the most common EPP implementation bug; it is unit-tested in `pkg/epp/frame/`.
- **DENIC RRI is text-based, not XML** — DENIC's RRI protocol uses a `key:value` line format over plain TCP with MD5-hashed passwords. `RRIAdapter` wraps `github.com/DENICeG/go-rriclient` and bridges it to the `Registrar` interface.
- **Build tags separate test layers** — `//go:build unit` for mock-server tests, `//go:build integration` for OT&E tests. `go test ./...` runs only compile-time assertions. See [CONVENTIONS.md](../CONVENTIONS.md) section 8.
