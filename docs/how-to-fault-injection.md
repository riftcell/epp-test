# How-To: Fault Injection

The standalone mock servers (`mock-epp-server` and `mock-rri-server`) support configurable fault simulation to verify that your EPP or RRI client library handles failure conditions correctly. Faults are configured via CLI flags for simple one-liner cases, or via a YAML fault profile for multi-rule scenarios — and explicitly-set CLI flags always override the corresponding YAML values.

> **Using Docker?** Every `go run ./cmd/mock-epp-server` example below works with the `riftcell/epp-mock` image. Replace the `go run` prefix with `docker run --rm -p 7700:7700 riftcell/epp-mock:latest`, then add the flags. For RRI, use `docker run --rm -p 7701:7701 --entrypoint /mock-rri-server riftcell/epp-mock:latest`. To use a YAML fault profile, mount it into the container, e.g. `-v "$PWD/fault-profile.yaml:/fault-profile.yaml:ro"`, and pass `--fault-profile=/fault-profile.yaml`. See [How-To: Docker Mock](how-to-docker-mock.md).

## Quick Start

```bash
# Fail every login attempt (test client EPP 2200 / RRI RESULT:failed error handling)
go run ./cmd/mock-epp-server --login-mode=always

# Add 2-second delay before greeting (test client connect timeout)
go run ./cmd/mock-epp-server --connect-delay=2s

# Load a YAML fault profile
go run ./cmd/mock-epp-server --fault-profile=fault-profile.yaml
```

---

## CLI Flags Reference

### Server Flags (not faults)

| Flag | Server | Default | Description |
|------|--------|---------|-------------|
| `-addr=<host:port>` | EPP, RRI | EPP `127.0.0.1:7700`, RRI `127.0.0.1:7701` | Listen address. Defaults to `$EPP_MOCK_ADDR` / `$RRI_MOCK_ADDR` when set (the Docker image sets them to `0.0.0.0:<port>`). |
| `-mode=<mode>` | EPP | `stateful` | `stateful` or `stateless` (v1.2.2 behaviour). Defaults to `$EPP_MOCK_MODE`. |
| `-auth=<mode>` | EPP | `any` | `any` or `strict`. Defaults to `$EPP_MOCK_AUTH`. |
| `-auth-file=<path>` | EPP | none | YAML users file for `-auth strict`. Defaults to `$EPP_MOCK_AUTH_FILE`. |
| `-strict-services` | EPP | `false` | Reject undeclared services. Defaults to `$EPP_MOCK_STRICT_SERVICES`. |
| `-san=<names>` | EPP | `""` | Comma-separated extra hostnames or IPs for the self-signed certificate (always valid for `localhost` and `127.0.0.1`), e.g. a Docker Compose service name. |

With the `riftcell/epp-mock` image the listen address comes from `EPP_MOCK_ADDR` / `RRI_MOCK_ADDR` (`0.0.0.0`), so you can append fault flags without `-addr`.

### EPP Server (10 fault flags)

| Flag | Environment variable | Default | Description |
|------|----------------------|---------|-------------|
| `--fault-profile=<path>` | none | `""` | Load all faults from a YAML file; explicitly-set flags override YAML values |
| `--fault-profile-yaml=<yaml>` | `EPP_MOCK_FAULT_PROFILE_YAML` | `""` | The same profile as inline YAML text or base64, no file needed (since v1.5.0). Exclusive with `--fault-profile`. See [Inline fault YAML](#9-inline-fault-yaml) |
| `--connect-delay=<dur>` | none | `""` | Sleep after the TLS handshake and before the greeting (e.g. `2s`, `500ms`) |
| `--login-mode=<mode>` | none | `""` | `always` \| `flap` \| `hang` \| `disconnect` |
| `--login-fail-count=<N>` | none | `0` | Number of logins to fail before allowing (flap mode) |
| `--response-delay=<dur>` | none | `""` | Sleep before every non-login response: a duration (`200ms`) or a range (`50ms-500ms`, since v1.5.0) |
| `--disconnect-after=<N>` | none | `0` | Close connection after N operations; `0` = disabled |
| `--malformed-frame=<kind>` | none | `""` | `length_overflow` \| `length_huge` \| `zero_length` \| `short_header` \| `truncate_close` \| `invalid_xml` \| `garbage`. The last two are EPP only; the first five are described under [Malformed frames](#5-malformed-frames) |
| `--split-writes=<bytes>[,<delay>]` | `EPP_MOCK_SPLIT_WRITES` | `""` | Write every response in pieces of that size, pausing between pieces (since v1.5.0). See [Split writes](#12-split-writes) |
| `--fault-mismatch=<op>` | none | `""` | Command that gets a mismatch response (EPP only), e.g. `domain:create`. Matched by command name regardless of namespace prefix; see [Matching operations](#matching-operations) |

`--rand-seed` (`EPP_MOCK_RAND_SEED`) seeds the draws of delay ranges as well as generated authInfo; see [Random delay ranges](#11-random-delay-ranges-and-rand-seed). `login_delay`, `logins` and per-rule `malformed_frame` have no flag; they are YAML keys (see the schema below).

### RRI Server (9 fault flags)

| Flag | Environment variable | Default | Description |
|------|----------------------|---------|-------------|
| `--fault-profile=<path>` | none | `""` | Load all faults from a YAML file; explicitly-set flags override YAML values |
| `--connect-delay=<dur>` | none | `""` | Sleep before first RRI frame read (e.g. `2s`, `500ms`) |
| `--login-mode=<mode>` | none | `""` | `always` \| `flap` \| `hang` \| `disconnect` |
| `--login-fail-count=<N>` | none | `0` | Number of logins to fail before allowing (flap mode) |
| `--response-delay=<dur>` | none | `""` | Sleep before every non-login response: a duration or a range (`50ms-500ms`) |
| `--disconnect-after=<N>` | none | `0` | Close connection after N operations; `0` = disabled |
| `--malformed-frame=<kind>` | `RRI_MOCK_MALFORMED_FRAME` | `""` | `length_overflow` \| `length_huge` \| `zero_length` \| `short_header` \| `truncate_close` (since v1.5.0) |
| `--split-writes=<bytes>[,<pause>]` | `RRI_MOCK_SPLIT_WRITES` | `""` | Write every response in pieces (since v1.5.0) |
| `--rand-seed=<N>` | `RRI_MOCK_RAND_SEED` | random, logged | Seed for delay ranges (since v1.5.0) |

Note: `invalid_xml` and `garbage` are EPP-only and are **not available on the RRI server**. The RRI body is `key: value` text, so XML corruption does not apply; `--fault-mismatch` / `RRI_MOCK_FAULT_MISMATCH` is available, see [RRI Logical Mismatch](#rri-logical-mismatch); the RRI server refuses a profile that asks for XML corruption. The RRI mock has no `/faults` endpoint: change RRI faults by restarting it with other flags.

---

## Fault Categories

### 1. Connection Delay

**Simulates:** slow TLS handshake, network congestion, or an overloaded server that is slow to accept new connections.

**Useful for:** verifying that the client sets a connect/dial timeout and returns an error rather than blocking indefinitely.

```bash
# EPP: 2-second sleep before the TLS greeting frame
go run ./cmd/mock-epp-server --connect-delay=2s

# RRI: 500ms sleep before the first ReadRRIFrame call
go run ./cmd/mock-rri-server --connect-delay=500ms
```

`connect_delay` starts after the TLS handshake (since v1.5.0; before that it started before the handshake). A TLS health probe, such as the image `healthcheck`, therefore never waits for it.

**Client observes:** if the client's dial/connect timeout is shorter than `--connect-delay`, the connection attempt returns a deadline-exceeded or `i/o timeout` error before any protocol data is exchanged.

---

### 2. Login Failures

**Simulates:** wrong credentials, temporary account lockout, an authentication service outage, or a server under rolling restart.

**Useful for:** verifying retry logic, exponential backoff, and correct error propagation for each login failure mode.

| Mode | Server behavior | Client observes |
|------|----------------|-----------------|
| `always` | Every login returns EPP 2200 / RRI `RESULT: failed` | Auth error on every attempt |
| `flap` | First N logins fail (2200 / failed), then succeed | N failures followed by success |
| `hang` | Server reads the login frame and never responds | Read deadline/timeout error |
| `disconnect` | Server closes TCP immediately after receiving the login frame | EOF / connection reset |

```bash
go run ./cmd/mock-epp-server --login-mode=always
go run ./cmd/mock-epp-server --login-mode=flap --login-fail-count=3
go run ./cmd/mock-epp-server --login-mode=hang
go run ./cmd/mock-epp-server --login-mode=disconnect
```

Note: `hang` mode requires the client to have a read deadline set. Without one, the client blocks indefinitely waiting for a response that never arrives.

---

### 3. Abrupt Disconnection

**Simulates:** server crash, network drop, or resource exhaustion after a partial session.

**Useful for:** verifying the client detects EOF, does not hang, and returns a clear error to the caller rather than silently retrying or panicking.

| Variant | How to trigger | Server behavior |
|---------|---------------|-----------------|
| `pre-greeting` | YAML `disconnect_at: "pre-greeting"` | Accept TCP connection, then close before sending any protocol data |
| `post-greeting` | YAML `disconnect_at: "post-greeting"` | Send EPP greeting (or accept first RRI frame), then close |
| `after-N-ops` | `--disconnect-after=N` | Close when the operation count exceeds N; the (N+1)th operation gets no response |
| `on-specific-op` | YAML `per_op: [{match: "...", disconnect: true}]` | Close when a matching operation arrives |

```bash
# Close after 3 operations (ops 1-3 succeed; op 4 gets EOF)
go run ./cmd/mock-epp-server --disconnect-after=3

# Close on domain:create (via YAML per_op rule)
go run ./cmd/mock-epp-server --fault-profile=disconnect-on-create.yaml
```

Note: `pre-greeting` and `post-greeting` disconnect modes must be configured via a YAML fault profile or inline YAML (`--fault-profile-yaml`) — they are not available as CLI flags.

---

### 4. Response Delays

**Simulates:** a slow backend database, registry-side throttling, or a high-latency network path between the client and registry.

**Useful for:** verifying the client sets per-operation read deadlines and times out cleanly; also useful for throughput benchmarking under simulated latency.

Global delay applies to every non-login response. Per-op delays from the YAML `per_op` list are additive on top of the global delay: if the global is 100ms and a matching per-op rule adds 400ms, that operation waits 500ms total. A delay can also be a range such as `50ms-500ms`; see [Random delay ranges](#11-random-delay-ranges-and-rand-seed).

```bash
# 200ms before every response
go run ./cmd/mock-epp-server --response-delay=200ms

# 100ms global + extra 400ms only for domain:create (500ms total for that op)
# Requires a YAML profile: per_op: [{match: "domain:create", delay: "400ms"}]
go run ./cmd/mock-epp-server --response-delay=100ms --fault-profile=slow-create.yaml
```

#### Delaying the login

`--response-delay` and per-op delays do not apply to the greeting or to login; use `login_delay` to delay only the login response (since v1.5.0). `login_delay` takes the same forms as `response_delay` (a duration or a range) and has no CLI flag:

```yaml
login_delay: 300ms
```

Sample: [`examples/faults/random_delay_test.go`](../examples/faults/random_delay_test.go) (`TestLoginDelay`).

`login_delay` sleeps before the login outcome is decided, so it delays every outcome: success, denial (`login_mode: always` or `flap`), hang and disconnect. In stateful mode the sleep does not hold the command lock, so `/reset` and other connections are not blocked.

For example, the close of a `disconnect` login comes only after the delay:

```yaml
login_delay: 300ms
login_mode: disconnect
```

To confirm that `response_delay` alone leaves the login fast, run a server with only this profile and time the login; the greeting and login return at once and the first command waits:

```yaml
response_delay: 300ms
```

Sample: `TestResponseDelayDoesNotDelayLogin` in the same file.

---

## Matching operations

The `match` value of a `per_op` rule and the `--fault-mismatch` flag select commands by name, not by text in the request:

- Names are `domain|contact|host` combined with `check|info|create|update|delete|renew|transfer` (for example `domain:create`), plus `poll`.
- Matching works for `domain:`, any other prefix (`d:`) and default-namespace clients, because commands are recognised by namespace URI.
- `*` globs work on either side: `domain:*`, `*:create`, or `*` for every classified command.
- Any other value (for example `example.com` or `check`) is matched as a substring of the raw request XML, as in v1.2.x, so existing profiles keep working.
- `login`, `logout` and `hello` cannot be targeted by name; use `--login-mode` for login faults. `hello` still counts toward `--disconnect-after`.
- Frames rejected with result 2001 (DOCTYPE, processing instruction, nesting deeper than 64) never reach the fault engine and do not count toward any fault.
- Behaviour note: a legacy `match: "*"` never matched in v1.2.2; it now matches every classified command.

```yaml
per_op:
  - match: "*:create"      # domain:create, contact:create and host:create
    mismatch: true
```

### Faults and fixtures

Faults run first, so a delay or disconnect applies even when a response fixture matches, and a mismatch fault beats a fixture on the same command. `--fault-mismatch poll` has never affected poll, so poll fixtures still apply under it. See [how-to-fixtures.md](how-to-fixtures.md#precedence-and-pipeline).

---

### 5. Malformed Frames

**Problem.** A server implementation bug, wire-level data corruption, a dropped connection mid-frame or an unexpected protocol version. Use these frames to verify the client's frame parser handles corrupt data without panicking, hanging, allocating a gigabyte for a bogus length, or silently returning wrong results. The login response is never corrupted. With the global `malformed_frame` field the corruption is applied to the **first non-login response only** of a connection; all other responses are normal (a per-command rule is different: see [Per-command malformed frames](#10-per-command-malformed-frames)).

**Switch on.** Pick one surface:

| Surface | How |
|---------|-----|
| Flag | EPP `--malformed-frame=<kind>`; RRI `--malformed-frame=<kind>` |
| Env var | EPP none (use `EPP_MOCK_FAULT_PROFILE_YAML`); RRI `RRI_MOCK_MALFORMED_FRAME` |
| Go option | `fault.FaultProfile{MalformedFrame: kind}` with `epp.WithFaultProfile` in `pkg/mock/epp` (RRI: `rri.WithFaultProfile`) |
| eppmock option | `eppmock.WithMalformedFrame(kind)` for EPP and RRI (image 1.5.0 or newer) |
| Profile-file key | n/a for `--profile-file`; in a fault profile (`--fault-profile`, or inline) the key is `malformed_frame: <kind>` |

**Lifecycle defaults.** No. Faults never depend on `--lifecycle-defaults`.

**Request and response.** The five frame kinds write exact bytes and then close the connection.

`n` is the length of the valid response body. The header is a big-endian 32-bit value; EPP counts the header itself (RFC 5734), RRI counts the payload only.

| Kind | EPP bytes on the wire | RRI bytes on the wire | Client observes |
|------|----------------------|-----------------------|-----------------|
| `length_overflow` | header `n+4+100`, then the full body | header `n+100`, then the full body | The header promises 100 bytes more than arrive; the read ends with an unexpected EOF when the server closes |
| `length_huge` | `FF FF FF FF` only | `FF FF FF FF` only | A frame length of 4 GiB; the client must reject it, not allocate it |
| `zero_length` | `00 00 00 00` only | `00 00 00 00` only | A length of 0 (below the 4-byte minimum for EPP; an empty payload for RRI) |
| `short_header` | the first 2 bytes of the valid header | the first 2 bytes of the valid header | EOF in the middle of the length header |
| `truncate_close` | valid header, then the first `n/2` body bytes | valid header, then the first `n/2` body bytes | EOF in the middle of the body |

Two more kinds are EPP only and keep the connection open: `invalid_xml` (correct length, body `<?xml version="1.0"?><not valid xml<<<`) and `garbage` (correct length, body `FF FE 00 01 DE AD BE EF`).

```bash
go run ./cmd/mock-epp-server --malformed-frame=length_huge
go run ./cmd/mock-epp-server --malformed-frame=truncate_close
go run ./cmd/mock-epp-server --malformed-frame=invalid_xml
go run ./cmd/mock-rri-server --malformed-frame=short_header
```

Keep a read deadline on the client in every malformed-frame test, so a client that mishandles the short read fails the test instead of hanging it.

**Poll message.** None.

**Source and confidence.** Source: client feedback; behaviour defined by the mock, not a registry. Confidence: n/a (injected fault, no ledger rule key). Samples: `TestMalformedKindsOnWire` in [`examples/faults/malformed_frames_test.go`](../examples/faults/malformed_frames_test.go) reads the exact EPP bytes for all five kinds; `TestRRIMalformedKinds` in [`examples/faults/rri_faults_test.go`](../examples/faults/rri_faults_test.go) builds `mock-rri-server` and does the same for RRI.

---

### 6. Logical Mismatch (EPP; RRI below)

**Simulates:** a server that responds with data for a different resource than the one requested — a real bug class observed in some registry implementations under concurrent load.

**Useful for:** verifying the client validates that the response resource name matches the request, rather than blindly trusting the response payload.

The wrong name is hardcoded to be unambiguously wrong:
- `domain:create` request → response `domain:creData` contains `mismatch-sentinel.example` (not the requested domain)
- `contact:create` request → response `contact:creData` contains `MISMATCH-C` (not the requested contact ID)

```bash
# Mismatch on all domain:create operations
go run ./cmd/mock-epp-server --fault-mismatch=domain:create

# Mismatch on contact:create (via YAML per_op rule)
go run ./cmd/mock-epp-server --fault-profile=mismatch-contact.yaml
```

---

### RRI Logical Mismatch

**Simulates:** the RRI server answering CHECK or INFO for a different name than the one requested.

Set it with `--fault-mismatch=<selector>`, the environment variable `RRI_MOCK_FAULT_MISMATCH`, the `fault_mismatch` profile key, or `WithFaultMismatch` in Go (`WithRRIFaultMismatch` in eppmock, image 1.5.0 or newer). Selectors: `domain:info`, `contact:check`, `domain:*`, `*`.

```bash
go run ./cmd/mock-rri-server --mode=stateful --fault-mismatch=domain:info
```

What is swapped: the `Domain`, `Domain-Ace` and `Handle` values in successful CHECK and INFO answers become `mismatch-<name>`. In stateful mode the mock rewrites its own answers. In scripted mode the binary appends the `Domain`/`Domain-Ace` or `Handle` lines to CHECK and INFO answers (a non-standard extension, since scripted answers have no name line).

Exempt: failures, CREATE, UPDATE, CHHOLDER, DELETE, RESTORE and answers without a name. With the option unset the output is byte-identical to earlier releases.

A `fault_mismatch` key in a fault profile used with mock-rri-server now takes effect; it was ignored before.

## Runtime and Scoped Faults

### 7. Runtime faults via /faults

**Problem.** With a fault flag you restart the server for every scenario. With the admin API you change faults while the server runs, between two steps of one test (since v1.5.0, EPP only).

**Switch on.** Start the server with the admin listener, then call `/faults`.

- Flag: `--admin-addr=127.0.0.1:8700`; off loopback you also need `--admin-token`.
- Env var: `EPP_MOCK_ADMIN_ADDR`, and `EPP_MOCK_ADMIN_TOKEN` for the token.
- Go option: `epp.WithAdmin("")` in `pkg/mock/epp` for the in-process simulator.
- eppmock option: `eppmock.WithAdmin()` (image 1.5.0 or newer).
- Profile-file key: n/a (`--profile-file` has no fault keys; the body of `PUT /faults` is a fault profile).

**Lifecycle defaults.** No. Faults never depend on `--lifecycle-defaults`.

**Request and response.**

| Call | Effect |
|------|--------|
| `PUT /faults` | Replaces the whole profile. Body is YAML (default) or JSON (`Content-Type: application/json`). Answers 200 with the stored profile. |
| `GET /faults` | Returns the active profile as JSON, or YAML with `Accept: application/yaml`. |
| `DELETE /faults` | Clears the profile to empty. It does not restore the profile the server started with. |

```yaml
login_mode: always
```

```bash
curl -X PUT -H "Authorization: Bearer $EPP_MOCK_ADMIN_TOKEN" \
  --data-binary $'login_mode: always\n' http://127.0.0.1:8700/faults
```

- A new profile applies to connections opened afterwards. A connection that is already open keeps the profile it started with.
- `POST /reset` resets the registry but leaves the fault profile in place.
- A body with an unknown key or a bad value is refused with 400 and the message names the key (`login_mod` for a typo of `login_mode`). The stored profile stays as it was.
- Other content types give 415. The token is required whenever one is configured.

Go: `admin.New(url, token).SetFaults(ctx, body, "")` from `pkg/mock/admin`, or on an eppmock container `SetFaultsYAML(ctx, yaml)`, `SetFaults(ctx, profile)`, `Faults(ctx)` and `ClearFaults(ctx)`. These need an image of 1.5.0 or newer.

**Poll message.** None.

**Source and confidence.** Source: client feedback; behaviour defined by the mock, not a registry. Confidence: n/a (injected fault, no ledger rule key). Sample: `TestRuntimeFaultsViaAdmin` in [`examples/faults/runtime_faults_test.go`](../examples/faults/runtime_faults_test.go).

---

### 8. Limiting faults to a login

**Problem.** Several test registrars share one server and only one of them should see the fault.

**Switch on.** Set `logins` to a list of login clIDs (since v1.5.0). It is a YAML key of a fault profile only: Flag n/a, Env var n/a (use `EPP_MOCK_FAULT_PROFILE_YAML` to carry the YAML), Go option `fault.FaultProfile{Logins: ...}` with `epp.WithFaultProfile` in `pkg/mock/epp`, eppmock option `eppmock.WithFaultProfileYAML(yaml)` (image 1.5.0 or newer), Profile-file key n/a (`--profile-file` has no fault keys). Profile-level `logins` limits `login_mode`, `login_delay`, `response_delay`, `disconnect_after`, `fault_mismatch`, `malformed_frame` and `split_writes` to those logins. Each `per_op` rule can have its own `logins`.

**Lifecycle defaults.** No. Faults never depend on `--lifecycle-defaults`.

**Request and response.**

```yaml
logins: [fault-login-hang]
login_mode: hang
```

With this profile the login of `fault-login-hang` gets no response; every other login works. The server learns the clID from the login frame, so the scope is known before the login outcome is decided.

- `per_op` rules are limited only by their own `logins`, not by the profile-level list. When the first matching rule is scoped to other logins it is skipped and the scan continues with the next rule.
- `disconnect_after` counts every command on the connection. The disconnect fires only if the connection's login is listed.
- A scoped `split_writes` never splits the greeting or the response to an unknown login; it applies once the login clID is known. An unscoped `split_writes` covers the greeting.
- Faults that fire before any login is known cannot be login-scoped: `connect_delay` and `disconnect_at`. A profile that combines them with `logins` is refused and the error names the field:

```yaml
logins: [fault-login-hang]
connect_delay: 1s
```

**Poll message.** None.

**Source and confidence.** Source: client feedback; behaviour defined by the mock, not a registry. Confidence: n/a (injected fault, no ledger rule key). Sample: `TestLoginScopedHang`, `TestLoginScopeRefusesPreLoginFaults` in [`examples/faults/login_scope_test.go`](../examples/faults/login_scope_test.go).

---

### 9. Inline fault YAML

**Problem.** A Docker or CI job has no convenient place for a profile file.

**Switch on.** Since v1.5.0:

| Surface | How |
|---------|-----|
| Flag | EPP `--fault-profile-yaml='<yaml>'` |
| Env var | `EPP_MOCK_FAULT_PROFILE_YAML` |
| Go option | `fault.ParseProfile([]byte(yaml))`, then `epp.WithFaultProfile(profile)` in `pkg/mock/epp` |
| eppmock option | `eppmock.WithFaultProfileYAML(yaml)` (image 1.5.0 or newer) |
| Profile-file key | n/a (the inline text is itself a fault profile; `--profile-file` has no fault keys) |

**Lifecycle defaults.** No. Faults never depend on `--lifecycle-defaults`.

**Request and response.** The value is YAML text or the same text in base64. It cannot be combined with `--fault-profile` (exit code 2). Explicit fault flags override the inline values, as with a profile file. Unknown keys are an error that names the key: inline YAML is checked strictly, while a profile file given with `--fault-profile` keeps accepting unknown keys as in v1.4.

```yaml
disconnect_at: post-greeting
```

```bash
docker run --rm -p 7700:7700 \
  -e EPP_MOCK_FAULT_PROFILE_YAML=$'disconnect_at: post-greeting\n' \
  riftcell/epp-mock:latest
```

**Poll message.** None.

**Source and confidence.** Source: client feedback; behaviour defined by the mock, not a registry. Confidence: n/a (injected fault, no ledger rule key). Sample: `TestInlineProfileDisconnectAtPostGreeting`, `TestInlineProfileRejectsUnknownKey` in [`examples/faults/login_scope_test.go`](../examples/faults/login_scope_test.go). The first parses the text with the function the server uses.

---

### 10. Per-command malformed frames

**Problem.** The global `malformed_frame` corrupts the first response after login, whichever command it answers. To test how the client handles a broken `domain:create` response you need to pick the command.

**Switch on.** Give a `per_op` rule a `malformed_frame` (since v1.5.0). It takes the same kinds as the global field. Flag n/a, Env var n/a (use `EPP_MOCK_FAULT_PROFILE_YAML`), Go option `fault.PerOpRule{MalformedFrame: kind}` inside a profile passed to `epp.WithFaultProfile` in `pkg/mock/epp`, eppmock option `eppmock.WithFaultProfileYAML(yaml)` (image 1.5.0 or newer), Profile-file key n/a (`--profile-file` has no fault keys; the key `malformed_frame` sits in a `per_op` rule of a fault profile).

**Lifecycle defaults.** No. Faults never depend on `--lifecycle-defaults`.

**Request and response.**

```yaml
per_op:
  - match: domain:create
    malformed_frame: truncate_close
```

With this profile a `domain:check` response is intact and the `domain:create` response is cut in half. The global field fires once per connection; a per-command rule fires on every matching command, though the kinds that close the connection end the session at the first match. `match` follows the rules under [Matching operations](#matching-operations).

**Poll message.** None.

**Source and confidence.** Source: client feedback; behaviour defined by the mock, not a registry. Confidence: n/a (injected fault, no ledger rule key). Sample: `TestPerOpMalformedFrame` in [`examples/faults/malformed_frames_test.go`](../examples/faults/malformed_frames_test.go).

---

### 11. Random delay ranges and rand-seed

**Problem.** A fixed delay finds timeout bugs at one value. Jitter finds them across a range, but a failing run must be repeatable.

**Switch on.** Since v1.5.0: write `response_delay`, `login_delay` or a per-op `delay` as `min-max`. Flag: `--response-delay=50ms-500ms` and `--rand-seed=42`. Env var: `EPP_MOCK_RAND_SEED` (RRI: `RRI_MOCK_RAND_SEED`). Go option: `epp.WithRandSeed(42)` in `pkg/mock/epp` (RRI: `rri.WithRandSeed`) plus a fault profile. eppmock option: `eppmock.WithFaultProfileYAML(yaml)` (image 1.5.0 or newer); n/a for the seed, use `WithArgs("-rand-seed=42")`. Profile-file key: n/a (`--profile-file` has no fault keys; the keys sit in a fault profile).

**Lifecycle defaults.** No. Faults never depend on `--lifecycle-defaults`.

**Request and response.**

```yaml
response_delay: 50ms-500ms
```

Each delay is drawn between the two values, both included. Every connection has its own seeded stream. With `--rand-seed=42` (`EPP_MOCK_RAND_SEED`, `RRI_MOCK_RAND_SEED`; `epp.WithRandSeed(42)` in Go) connection N draws the same delays on every run, so the Nth connection is reproducible when connections arrive in the same order. Without a seed the server picks one and logs it. Connection numbers are not consumed by health probes: the EPP server returns before assigning a number for the probe handshake, and the RRI mock takes its number only after the first byte arrives, so a bare connect-and-close takes none.

**Poll message.** None.

**Source and confidence.** Source: client feedback; behaviour defined by the mock, not a registry. Confidence: n/a (injected fault, no ledger rule key). Sample: `TestSeededRangeIsReproducible`, `TestRangeAppliesToCommands` in [`examples/faults/random_delay_test.go`](../examples/faults/random_delay_test.go).

---

### 12. Split writes

**Problem.** TCP may deliver a frame in many small reads. A client that assumes one `Read` returns a whole frame, or even a whole header, works on loopback and breaks in production.

**Switch on.** Since v1.5.0:

| Surface | How |
|---------|-----|
| Flag | EPP `--split-writes=<bytes>[,<delay>]`; RRI `-split-writes <bytes>[,<pause>]` |
| Env var | EPP `EPP_MOCK_SPLIT_WRITES`; RRI `RRI_MOCK_SPLIT_WRITES` |
| Go option | `fault.FaultProfile{SplitWrites: ...}` with `epp.WithFaultProfile` in `pkg/mock/epp` (RRI: `rri.WithFaultProfile`) |
| eppmock option | `eppmock.WithSplitWrites(bytes, delay)` for EPP and RRI (image 1.5.0 or newer) |
| Profile-file key | n/a for `--profile-file`; in a fault profile the key is `split_writes: "<bytes>[,<delay>]"` (quote a bare number) |

**Lifecycle defaults.** No. Faults never depend on `--lifecycle-defaults`.

**Request and response.**

```yaml
split_writes: "4,5ms"
```

Every response, header and body counted together, is written in pieces of that many bytes, with the pause between pieces. Over EPP each piece is its own TLS record, so the client sees the boundaries. The RRI wire is plain TCP: give a non-zero pause (for example `5,10ms`), or TCP may merge the pieces before the client reads them.

```bash
go run ./cmd/mock-rri-server -split-writes 5,10ms
```

**Poll message.** None.

**Source and confidence.** Source: client feedback; behaviour defined by the mock, not a registry. Confidence: n/a (injected fault, no ledger rule key). Samples: `TestSplitWritesGreeting` in [`examples/faults/split_writes_test.go`](../examples/faults/split_writes_test.go) for EPP and `TestRRISplitWrites` in [`examples/faults/rri_faults_test.go`](../examples/faults/rri_faults_test.go) for RRI.

---

### 13. Delay and reset

A command sleeping in a fault delay does not block `/reset` or other connections. If a reset lands during the delay, that connection's session is dropped after the delay, as for any session older than the reset. The reset itself closes the open connections, so the client of the delayed command sees its connection close.

---

## YAML Fault Profile

Use a YAML fault profile when you need multi-rule scenarios, want to reuse a configuration across runs, or need to configure `disconnect_at` (which has no CLI flag equivalent). The YAML schema is identical for both EPP and RRI servers.

### Complete Schema

```yaml
# fault-profile.yaml
# Load with: --fault-profile=fault-profile.yaml
# Flags explicitly set on the command line override these YAML values.

connect_delay: "2s"        # sleep after the TLS handshake, before the greeting (EPP) or first read (RRI)
response_delay: "100ms"    # global sleep before every non-login response; a range "50ms-500ms" is also allowed
login_delay: "300ms"       # sleep before the login outcome only (since v1.5.0); same forms as response_delay
login_mode: "flap"         # always | flap | hang | disconnect
login_fail_count: 3        # for flap: number of login failures before allowing
logins: []                 # limit the profile-level faults to these login clIDs (since v1.5.0)

# Timing-based disconnect. Configure only via YAML (no CLI flag).
# "pre-greeting"  — close before any protocol data is sent
# "post-greeting" — close after EPP greeting is sent / after RRI connection is accepted
disconnect_at: ""

disconnect_after: 0        # close after N non-login operations; 0 = disabled
malformed_frame: ""        # length_overflow | length_huge | zero_length | short_header | truncate_close; EPP only: invalid_xml | garbage
split_writes: ""           # "<bytes>[,<delay>]", e.g. "4,5ms" (since v1.5.0)
fault_mismatch: ""         # EPP only: command name or glob (e.g. "domain:create"); other values match raw XML

per_op:
  - match: "domain:check"
    delay: "400ms"         # additional delay (additive with response_delay); a range is allowed
  - match: "domain:create"
    mismatch: true         # respond with mismatch-sentinel.example
  - match: "contact:info"
    disconnect: true       # close when this op arrives
  - match: "domain:renew"
    malformed_frame: zero_length   # corrupt only this response (since v1.5.0)
    logins: [reg-a]                # only for this login (since v1.5.0)
  - match: "domain:update"
    result_code: 2400      # override result code (reserved; future use)
```

Unknown keys: a profile file given with `--fault-profile` ignores them, as in v1.4. Inline YAML, `PUT /faults` and `fault.LoadProfileStrict` reject them with an error that names the key, so a typo cannot silently disable a fault.

### Named Example Profiles

**`slow-login.yaml`** — simulate overloaded server before TLS handshake

```yaml
# slow-login.yaml — simulate overloaded server before TLS handshake
connect_delay: "3s"
```

Usage: `go run ./cmd/mock-epp-server --fault-profile=slow-login.yaml`

---

**`disconnect-on-create.yaml`** — drop connection on domain:create

```yaml
# disconnect-on-create.yaml — test client reconnect after mid-session drop
per_op:
  - match: "domain:create"
    disconnect: true
```

Usage: `go run ./cmd/mock-epp-server --fault-profile=disconnect-on-create.yaml`

---

**`flap-then-succeed.yaml`** — 2 login failures then allow

```yaml
# flap-then-succeed.yaml — simulate recovering authentication service
login_mode: "flap"
login_fail_count: 2
```

Usage: `go run ./cmd/mock-epp-server --fault-profile=flap-then-succeed.yaml`

---

## Combining Faults

Faults compose. You can pass multiple flags to stack multiple fault behaviors in a single server run:

```bash
go run ./cmd/mock-epp-server \
  --connect-delay=1s \
  --login-mode=flap \
  --login-fail-count=2 \
  --response-delay=100ms \
  --disconnect-after=5
```

With `--fault-profile`, individually-set flags override only the corresponding YAML keys. You can use a shared base profile and tweak one value per run:

```bash
# Use the profile but increase connect delay for this run only
go run ./cmd/mock-epp-server \
  --fault-profile=flap-then-succeed.yaml \
  --connect-delay=5s
```

---

## Faults in stateful mode

All flags and profiles work in both modes. In stateful mode (the default for EPP):

- `--login-mode` takes precedence over real auth when it denies, hangs or disconnects. The successful attempt of `flap` still goes through `--auth strict`.
- `--login-mode always` answers `2200 Authentication error`. Stateless mode keeps "Authentication error; server closing connection".
- A repeat login in a logged-in session gets `2002` and does not count as a flap attempt.
- Login and logout never count toward `--disconnect-after`. Commands rejected with `2002` before login do count.
- Mismatch replaces only responses that would have succeeded. It never replaces a `2002`, `2307`, `2103` or `2306`.
- Malformed-frame faults never affect login responses.

---

## What to Assert in Client Tests

| Fault | Client observes | Assert |
|-------|-----------------|--------|
| `--login-mode=always` | EPP 2200 / RRI `RESULT: failed` | Error type is auth failure, not timeout |
| `--login-mode=flap --login-fail-count=2` | First 2 logins fail, 3rd succeeds | Client eventually succeeds after 2 retries |
| `--login-mode=hang` | Login read blocks until deadline | Error is i/o timeout, not auth failure |
| `--login-mode=disconnect` | EOF after login frame sent | Client detects EOF, does not panic |
| `--connect-delay=5s` (with short timeout) | Dial/connect times out | Error is timeout before any data received |
| `--disconnect-after=2` | 3rd op returns EOF | Client detects disconnect, returns error |
| YAML `disconnect_at: "pre-greeting"` | EOF immediately on connect | No greeting received; error on first read |
| `--malformed-frame=length_overflow` | First post-login read blocks until deadline | Error is i/o timeout, not parse error |
| `--malformed-frame=invalid_xml` | First post-login response is unparseable | Error is XML parse error, not panic |
| `--malformed-frame=garbage` | First post-login response is non-UTF8 | Error is decode/parse error |
| `--fault-mismatch=domain:create` | `creData` contains `mismatch-sentinel.example` | Client returns error: response name does not match requested name |
| `--malformed-frame=length_huge` | A frame length of `0xFFFFFFFF` | Client rejects the length without allocating |
| `--malformed-frame=zero_length` | A frame length of 0 | Client returns a framing error, not an empty message |
| `--malformed-frame=short_header` | 2 bytes, then EOF | Client reports a truncated header |
| `--malformed-frame=truncate_close` | Half a body, then EOF | Client reports an unexpected EOF |
| `logins: [x]` with `login_mode: hang` | Only login `x` gets no response | Login `x` times out, other logins succeed |
| `login_delay: 300ms` | Login takes 300ms or more, commands do not | Login timeout applies, command timeout does not |
| `response_delay: 50ms-500ms` with `--rand-seed` | Same delays on every run | A failing run can be replayed |
| `--split-writes=4,5ms` | Frames arrive in reads of at most 4 bytes | Client reassembles header and body across reads |
