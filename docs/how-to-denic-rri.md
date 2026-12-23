# How-To: DENIC RRI

This guide explains how to test DENIC domain operations using the EPP Test Framework. DENIC uses a proprietary text-based TCP protocol called **RRI** (Registry Registrar Interface) instead of EPP XML. The framework bridges RRI to the standard `Registrar` interface via `DENICAdapter`, so scenario files look identical to EPP scenarios — only the registrar key and operation mapping differ.

It is anchored to the `denic_rri` conformance scenario (`scenarios/conformance/denic_rri.yaml`), which covers TRANSIT (move into DENIC administration), AUTHINFO1/AUTHINFO2 (auth code creation), domain info, and delete. Provider change (CHPROV) and the other stateful commands are described under [Stateful mode](#stateful-mode); everything about them is documentation-based, not OT&E-verified.

See [Getting Started](getting-started.md) for setup instructions and [Config Reference](config-reference.md) for credential configuration.

## RRI Protocol Background

RRI is a line-oriented key:value protocol over plain TCP (not TLS from the client's perspective — DENIC terminates TLS at their gateway). Each RRI request and response consists of a version line, an action line, and zero or more `key:value` pairs. There is no XML.

**Framing:** each message is preceded by a 4-byte big-endian length header that counts the body only (unlike EPP, whose header also counts its own 4 bytes). See [How-To: Docker Mock](how-to-docker-mock.md#wire-protocol-essentials) for a side-by-side comparison and a PHP example.

**Password hashing:** DENIC RRI requires passwords to be transmitted as lowercase MD5 hex digests, not plaintext. The `RRIAdapter` calls `md5Hex(password)` before sending the `LOGIN` command. Do not bypass this — the `go-rriclient` library handles the hash, but the adapter pre-hashes to prevent double-hashing on reconnect.

**`go-rriclient` integration:** `DENICAdapter` wraps `github.com/DENICeG/go-rriclient/pkg/rri` v1.26.0 (official DENIC library, MIT license). `NoAutoRetry: true` is set to prevent the library from reconnecting with an already-hashed password.

## Registrar Interface Mapping

`DENICAdapter` translates `Registrar` method calls to RRI commands:

| Registrar Method | RRI Command |
|-----------------|-------------|
| `Login` | `LOGIN` (password is MD5-hashed before sending) |
| `Logout` | `LOGOUT` |
| `Ping` | no-op (RRI has no hello/keepalive) |
| `CreateDomain` | `CREATE` |
| `InfoDomain` | `INFO` |
| `DeleteDomain` | `DELETE` |
| `TransferDomain` (op=request) | `TRANSIT` |
| `TransferDomain` (op=authinfo1) | `CREATE-AUTHINFO1` |
| `TransferDomain` (op=authinfo2) | `CREATE-AUTHINFO2` |
| `TransferDomain` (op=chprov) | `CHPROV` |
| `TransferDomain` (other ops) | `EPPError{Code: 2101}` (not implemented) |

Contact and host operations return `EPPError{Code: 2101}` for DENIC — RRI manages contacts and hosts server-side; registrars do not create them directly.

## Conformance Scenario

The `denic_rri` scenario (`scenarios/conformance/denic_rri.yaml`) runs only against the `denic` registrar:

```yaml
name: denic_rri
rfc: "DENIC RRI domain operations"
matrix: [denic]

steps:
  - name: create
    op: create_domain
    params:
      name: conformance.de
      registrant: "DENIC-001"
      period: 1
    expect:
      code: 1000

  # op=request maps to TRANSIT per RRIAdapter.TransferDomain (moves the domain to DENIC administration).
  - name: transit
    op: transfer_domain
    params:
      name: conformance.de
      op: request
      auth_info: "x"
    expect:
      code: 1000

  # op=authinfo1 maps to CREATE-AUTHINFO1 (generates auth code with 5-day expiry).
  - name: authinfo1
    op: transfer_domain
    params:
      name: conformance.de
      op: authinfo1
    expect:
      code: 1000

  # op=authinfo2 maps to CREATE-AUTHINFO2 (DENIC generates a code and mails it to the holder).
  - name: authinfo2
    op: transfer_domain
    params:
      name: conformance.de
      op: authinfo2
    expect:
      code: 1000

  - name: info
    op: info_domain
    params:
      name: conformance.de
    expect:
      code: 1000

  - name: delete
    op: delete_domain
    params:
      name: conformance.de
    expect:
      code: 1000
```

### TRANSIT

**Problem.** A client has to test the move of its own domain into DENIC administration. `op: request` is a convenience mapping to the RRI `TRANSIT` command, not an EPP transfer request.

**Switch on.** Flag: `mock-rri-server --mode=stateful` (`--profile denic-test` selects the preset). Env var: `RRI_MOCK_MODE=stateful`. Go option: `rrimock.NewSimServer(t, rrimock.WithPreset("denic-test"))` from `pkg/mock/rri`. eppmock option: `eppmock.RunRRI(ctx, eppmock.WithRRIStateful(), eppmock.WithRRIPreset("denic-test"))`, image 1.5.0 or newer. Profile-file key: n/a, RRI has no profile files.

**Lifecycle defaults.** No. `--lifecycle-defaults` is an EPP option; the RRI mock has its own presets (`generic`, the default, and `denic-test`) selected with `--profile` / `RRI_MOCK_PROFILE`. Under `denic-test` nothing changes for TRANSIT.

**Request and response.** Send `op: request` with the step field `disconnect` (boolean, default false), which is passed through to TRANSIT. Success answers `code: 1000`. The previous RegAcc loses access, AuthInfo1 is deleted, AuthInfo2 is kept, and the general request and abuse contact are removed. With `disconnect: true` the nameservers are replaced by a DENIC web-page nameserver (the mock uses the constant `ns.transit.denic.invalid`); with `disconnect: false` they are kept. TRANSIT is not allowed for a domain in status `failed` (mock code `99000000008`). A new provider then takes the domain over with `CREATE-AUTHINFO2` followed by `CHPROV`; the step sequence is shown under [CHPROV](#chprov).

**Poll message.** None.

**Source and confidence.** Ledger rows `TRANSIT effects` (documented in the DENIC-29 handbook TRANSIT page, HIGH) and `TRANSIT details the handbook leaves open` (mock assumption). Documentation-based, not OT&E-verified. Sample: `TestSampleTransit` in [examples/rri/transit_queue_test.go](../examples/rri/transit_queue_test.go).

### AUTHINFO1

**Problem.** A losing provider has to hand a domain to a gaining RegAcc with a code it chose itself. `op: authinfo1` sends `CREATE-AUTHINFO1`.

**Switch on.** Flag: `mock-rri-server --mode=stateful` (`--profile denic-test` selects the preset). Env var: `RRI_MOCK_MODE=stateful`. Go option: `rrimock.NewSimServer(t, rrimock.WithPreset("denic-test"))` from `pkg/mock/rri`. eppmock option: `eppmock.RunRRI(ctx, eppmock.WithRRIStateful(), eppmock.WithRRIPreset("denic-test"))`, image 1.5.0 or newer. Profile-file key: n/a, RRI has no profile files.

**Lifecycle defaults.** No. `--lifecycle-defaults` is an EPP option; the RRI mock has its own presets (`generic`, the default, and `denic-test`) selected with `--profile` / `RRI_MOCK_PROFILE`. The preset does not change AuthInfo1.

**Request and response.** The code is chosen by the client (8 to 16 characters); go-rriclient hashes it with SHA-256, so the mock only ever sees the hash. It is valid for 1 to 30 days (`auth_info_expire`, `YYYY-MM-DD` or `YYYYMMDD`; the adapter default is now plus 5 days); an expiry outside the range answers `99000000007`. Only the administering RegAcc may create it, and a domain has at most one AuthInfo1 (a second one answers `63391068704`). The reply does not carry the code, because you chose it. The gaining RegAcc presents the same plaintext in `CHPROV`; a wrong code answers `63370088701`.

```yaml
- name: authinfo1
  op: transfer_domain
  params:
    name: sample-transfer.de
    op: authinfo1
    auth_info: "Transfer-2026"
    auth_info_expire: 2026-01-20
  expect:
    code: 1000
```

**Poll message.** `authinfoexpire` to the sponsor when an unused AuthInfo1 runs out.

**Source and confidence.** Ledger rows `AuthInfo1 creation` (DENIC-29 handbook, HIGH), `AuthInfo1 expiry range and boundary` (mock assumption, LOW) and `authinfoexpire message` (mock assumption, LOW). Documentation-based, not OT&E-verified. Sample: `TestSampleAuthInfo1` in [examples/rri/authinfo1_test.go](../examples/rri/authinfo1_test.go).

### AUTHINFO2

**Problem.** A gaining provider needs the code DENIC generates for the holder. `op: authinfo2` sends `CREATE-AUTHINFO2`.

**Switch on.** Flag: `mock-rri-server --mode=stateful` (`--profile denic-test` selects the preset and `--admin-addr` for the readback). Env var: `RRI_MOCK_MODE=stateful`, `RRI_MOCK_ADMIN_ADDR` (and `RRI_MOCK_ADMIN_TOKEN`) for the readback. Go option: `rrimock.NewSimServer(t, rrimock.WithPreset("denic-test"), rrimock.WithAdmin(""))` from `pkg/mock/rri`. eppmock option: `eppmock.RunRRI(ctx, eppmock.WithRRIStateful(), eppmock.WithRRIPreset("denic-test"), eppmock.WithAdmin())`, image 1.5.0 or newer. Profile-file key: n/a, RRI has no profile files. The readback is `RRIContainer.AuthInfo2(ctx, domain)`.

**Lifecycle defaults.** No. `--lifecycle-defaults` is an EPP option; the RRI mock has its own presets (`generic`, the default, and `denic-test`) selected with `--profile` / `RRI_MOCK_PROFILE`. Under preset `denic-test` the code is always `secret`; under other presets it is a random 16 character string.

**Request and response.** DENIC generates the code and mails it to the holder; any RegAcc may request it, and a domain has at most one AuthInfo2 (a second request answers `63393068704`). The mock exposes the code at `GET /domains/{name}/authinfo2` on the admin API (token protected). With `admin_url` and `admin_token` in the registrar config the adapter reads it back and returns it in `DomainResult.AuthInfo`, so a scenario can capture it as `${authinfo2.AuthInfo}`.

```yaml
- name: authinfo2
  op: transfer_domain
  params:
    name: sample-transfer.de
    op: authinfo2
  expect:
    code: 1000
- name: chprov
  op: transfer_domain
  params:
    name: sample-transfer.de
    op: chprov
    auth_info: "${authinfo2.AuthInfo}"
    holders: ["DENIC-1000002-HOLDER"]
    nameservers: ["ns1.example.net", "ns2.example.net"]
  expect:
    code: 1000
```

**Poll message.** `authinfo2notify` to the sponsor when an AuthInfo2 is requested.

**Source and confidence.** Ledger rows `AuthInfo2 creation` (DENIC-29 handbook, HIGH) and `AuthInfo2 value` (MEDIUM). Documentation-based, not OT&E-verified. Sample: `TestSampleAuthInfo2` in [examples/rri/authinfo2_test.go](../examples/rri/authinfo2_test.go).

### CHPROV

**Problem.** A gaining provider has to take a domain over from another RegAcc. `op: chprov` sends `CHPROV`.

**Switch on.** Flag: `mock-rri-server --mode=stateful` (`--profile denic-test` selects the preset). Env var: `RRI_MOCK_MODE=stateful`. Go option: `rrimock.NewSimServer(t, rrimock.WithPreset("denic-test"))` from `pkg/mock/rri`. eppmock option: `eppmock.RunRRI(ctx, eppmock.WithRRIStateful(), eppmock.WithRRIPreset("denic-test"))`, image 1.5.0 or newer. Profile-file key: n/a, RRI has no profile files.

**Lifecycle defaults.** No. `--lifecycle-defaults` is an EPP option; the RRI mock has its own presets (`generic`, the default, and `denic-test`) selected with `--profile` / `RRI_MOCK_PROFILE`. The preset only changes the redemption window and the AuthInfo2 code used here.

**Request and response.** It needs a matching AuthInfo1 or AuthInfo2 in `auth_info` and the gaining RegAcc's own holder contacts in `holders`; `general_request`, `abuse_contact`, `nameservers` and `dnskeys` are optional. A wrong code answers `63370088701`. Consumption rules: using AuthInfo1 deletes AuthInfo1; using AuthInfo2 deletes both; a holder change clears all AuthInfo. A domain in `redemptionPeriod` accepts only an AuthInfo2 that was requested after the DELETE.

```yaml
- name: chprov
  op: transfer_domain
  params:
    name: sample-transfer.de
    op: chprov
    auth_info: "${authinfo2.AuthInfo}"
    holders: ["DENIC-1000002-HOLDER"]
    nameservers: ["ns1.example.net", "ns2.example.net"]
    dnskeys: ["257 3 8 AAAABBBBCCCCDDDDEEEEFFFF"]
  expect:
    code: 1000
- name: transit
  op: transfer_domain
  params:
    name: sample-transfer.de
    op: request
    disconnect: true
  expect:
    code: 1000
```

**Poll message.** `chprovauthinfo` to the losing RegAcc after CHPROV.

**Source and confidence.** Ledger rows `CHPROV data`, `AuthInfo consumption` and `Redemption and CHPROV` (DENIC-29 handbook, HIGH) and `Holder change clears AuthInfo` (mock assumption, LOW; see the [evidence ledger](denic-rri-stateful-ledger.md)). Documentation-based, not OT&E-verified. Sample: `TestSampleChProv` in [examples/rri/chprov_test.go](../examples/rri/chprov_test.go).

## What to Assert

**`create_domain`** — Assert `code: 1000`. DENIC does not use a period/year model; the `period: 1` parameter is accepted but the RRI command does not include it.

**`transit`** — Assert `code: 1000`. A successful TRANSIT confirms the domain moved into DENIC administration; it is not a transfer to another registrar.

**`authinfo1`** — Assert `code: 1000`. The code is the one you passed in `auth_info`; the reply does not repeat it. Hand the same plaintext to the gaining RegAcc for `chprov`.

**`authinfo2`** — Assert `code: 1000`. DENIC generated a code. Read it through the admin API (`admin_url` / `admin_token` registrar config); the result is captured as `${authinfo2.AuthInfo}`.

**`chprov`** — Assert `code: 1000`. The domain now belongs to the gaining RegAcc.

**`info_domain`** — Assert `code: 1000`. Verify domain fields: `Name`, `ROID`, holder handle, registered date.

**`delete_domain`** — Assert `code: 1000`. Against the scripted mock the delete is immediate. In [stateful mode](#stateful-mode) DELETE moves the domain into the redemption period and RESTORE brings it back.

## Running the Scenario

```sh
# Unit test (mock RRI server, offline)
go test -tags unit -run TestDENICRRI ./scenarios/conformance/

# Integration test against DENIC OT&E (requires credentials)
EPP_REGISTRARS_DENIC_PASSWORD=secret \
  go test -tags integration -run TestDENICRRI/denic ./scenarios/conformance/
```

## Mock RRI Server

Unit tests use `pkg/mock/rri.MockRRIServer`, which listens on `127.0.0.1:0` (OS-assigned port) and replays scripted RRI responses. `t.Cleanup` handles teardown automatically — do not call `Close` manually. The type is constructed by one of two constructors that differ only in transport.

**Constructor comparison:**

| Constructor | Transport | Use when |
|-------------|-----------|----------|
| `NewMockRRIServer(t)` | Plain TCP | The RRI client dials plain TCP, or its dial hook is an injection point typed as a generic connection interface (satisfiable by a plain `net.Conn`). This is what the framework's own `DENICAdapter` / `RRIAdapter` tests use. |
| `NewMockRRIServerTLS(t)` | TLS (self-signed cert, `MinVersion` TLS 1.2) | The RRI client's dial hook is typed to return a concrete `*tls.Conn` — for example `wcs-externalapi`'s `rri.Client` and its `TLSDialHandler`. Such a hook cannot be pointed at a plain-TCP listener. |

**Decision rule:** if your client's dial hook can accept any `net.Conn`, use `NewMockRRIServer`; if it is typed to a concrete `*tls.Conn`, use `NewMockRRIServerTLS`.

Everything else — `Expect`/`Received` scripting, `AddUser` login simulation (including the MD5-hex password requirement described above), `SetDelay`, `DropConnection`, and `Addr()` — behaves identically on both. Only the transport differs.

**Certificate note:** the TLS certificate is self-signed and generated per server; no CA pool is provided. DENIC RRI clients dial with `InsecureSkipVerify`, so nothing validates the certificate chain — this is intentional, not an oversight.

```go
srv := rri.NewMockRRIServerTLS(t)
srv.AddUser("DENIC-Test", "s3cr3t")
conn, err := tls.Dial("tcp", srv.Addr(), &tls.Config{InsecureSkipVerify: true})
```

`WithClientConfig` injects a plain-TCP dialer in the framework's test path. Production `DENICAdapter` uses the default TLS dialer from `go-rriclient`.

## Stateful mode

The scripted mock above replays fixed answers. Stateful mode keeps a registry in memory: domains and contacts are created, read, changed and deleted, and the answers follow from what is stored. All of it is documentation-based, not OT&E-verified; every message code and rule carries its source and confidence in the [evidence ledger](denic-rri-stateful-ledger.md). Scripted mode stays the default and is unchanged.

### Starting it

| Where | How |
|-------|-----|
| CLI | `mock-rri-server --mode=stateful` |
| Environment | `RRI_MOCK_MODE=stateful` (also in Docker: `docker run -e RRI_MOCK_MODE=stateful ...`) |
| Go test | `srv := rri.NewSimServer(t, rri.WithPreset("denic-test"))` |
| Testcontainers | `eppmock.RunRRI(ctx, eppmock.WithRRIStateful(), eppmock.WithRRIPreset("denic-test"))`, needs image 1.5.0 or newer |

Settings, each as flag and environment variable: `--profile` / `RRI_MOCK_PROFILE` (`generic` or `denic-test`), `--seed-file` / `RRI_MOCK_SEED`, `--seed-yaml` / `RRI_MOCK_SEED_YAML`, `--clock-start` / `RRI_MOCK_CLOCK_START`, `--clock` / `RRI_MOCK_CLOCK` (`frozen` or `running`), `--rgp-redemption` / `RRI_MOCK_RGP_REDEMPTION`, `--failed-window` / `RRI_MOCK_FAILED_WINDOW`, `--failing-ns` / `RRI_MOCK_FAILING_NS`, `--failing-domain` / `RRI_MOCK_FAILING_DOMAIN`, `--user` / `RRI_MOCK_USERS`, `--admin-addr` / `RRI_MOCK_ADMIN_ADDR`, `--admin-token` / `RRI_MOCK_ADMIN_TOKEN` and `--fault-mismatch` / `RRI_MOCK_FAULT_MISMATCH`. Stateful-only settings are ignored with a warning in scripted mode; invalid values exit 2 before the port is bound. The Go options are `WithPreset`, `WithUsers`, `WithSeedYAML`, `WithSeedFile`, `WithAdmin`, `WithFailingNameservers`, `WithFailingDomains`, `WithRedemption`, `WithFailedWindow`, `WithFaultMismatch`, `WithClockStart`, `WithRunningClock`, `WithTLS`, `WithMaxFrame`, `WithLogger` and `WithRandSeed`; the simulator logs nothing by default. The eppmock options are `WithRRIStateful`, `WithRRIPreset`, `WithRRIFaultMismatch` and `WithAdmin`, and the container has `Reset`, `ResetWithSeed`, `AdvanceBy`, `RegistryState` and `SetPolicy`.

### Login

With no users configured, any login is accepted and the user name becomes the registrar account (RegAcc) that sponsors what it creates. With `--user name:password` (or `WithUsers`) login is strict and a failed login answers `83000000010`. Users and passwords are not part of the state: reset and seeds never touch them.

### Commands

| Command | What the mock does |
|---------|--------------------|
| CHECK | Answers `free`, `connect`, `failed`, `redemptionPeriod` or `invalid` for a name, plus account data for registered names |
| INFO | Nameservers, status, account data, holder, general request and abuse contact blocks. The sponsor sees everything; another account sees only the account id and name and empty contact blocks |
| CREATE | Stores the domain. Nameserver count outside 2 to 13, duplicates, missing glue and contact problems fail. A predelegation failure still succeeds with WARNING `33300102900` and status `failed` |
| UPDATE | Replaces the stored data wholesale, as RRI does: send every nameserver and contact you want to keep. A failed domain that passes the check returns to `connect` |
| CHHOLDER | Replaces the holders and clears AuthInfo |
| DELETE | Moves the domain into the redemption period |
| RESTORE | The deleting account takes a domain out of the redemption period |
| Contact CREATE, CHECK, INFO | Contacts of type PERSON, ORG and REQUEST; the handle must start with the account id for users named `DENIC-<digits>` |

Predelegation passes unless a nameserver host is in the failing list or the domain is in the failing-domain list; both lists are empty by default. A failed domain is removed when its window ends (no redemption period); a deleted one is removed when the redemption period ends. The window and period are measured on the virtual clock, which you move through the admin API.

Presets: `generic` (the default; redemption period and failed window 720 hours) and `denic-test`, which models the DENIC test environment: 24 hour redemption period and failed window, a fixed AuthInfo2 code `secret`, and the test-platform INFO line on successful changes. An explicit setting beats the preset.

Stateful commands added beyond the table above (documentation-based, not OT&E-verified):

| Command | What the mock does |
|---------|--------------------|
| CREATE-AUTHINFO1 / CREATE-AUTHINFO2 | See [AUTHINFO1](#authinfo1) and [AUTHINFO2](#authinfo2) |
| CHPROV | See [CHPROV](#chprov) |
| TRANSIT | See [TRANSIT](#transit) |
| QUEUE-READ / QUEUE-DELETE | See [Queue](#queue) |
| DNSKEY | See [DNSKEY](#dnskey) |
| NIS 2 verification blocks | See [NIS 2 verification](#nis-2-verification) |

Still unsupported: contact UPDATE and DELETE (answered with `99000000006`) and clock-driven NIS 2 verification deadlines. Use scripted mode for those.

### Queue

**Problem.** A client has to test its queue handling: reading one message at a time, deleting the oldest and handling an empty queue.

**Switch on.** Flag: `mock-rri-server --mode=stateful` --seed-yaml <yaml>. Env var: `RRI_MOCK_MODE=stateful`, `RRI_MOCK_SEED_YAML`. Go option: `rrimock.NewSimServer(t, rrimock.WithSeedYAML(seed))` from `pkg/mock/rri`. eppmock option: `eppmock.RunRRI(ctx, eppmock.WithRRIStateful(), eppmock.WithAdmin())` then `RRIContainer.ResetWithSeed(ctx, seed)` (`eppmock.WithSeedYAML` is EPP only), image 1.5.0 or newer. Profile-file key: n/a, RRI has no profile files. Seeding is only needed for the seed-only message types.

**Lifecycle defaults.** No. `--lifecycle-defaults` is an EPP option; the RRI mock has its own presets (`generic`, the default, and `denic-test`) selected with `--profile` / `RRI_MOCK_PROFILE`. Seeded queues are the same under both presets.

**Request and response.** Each RegAcc has its own queue. `QUEUE-READ` returns one message per read (the oldest, optionally filtered by `msgtype`) and `QUEUE-DELETE` removes only the oldest message, by id; reading an empty queue answers only `Msgcnt: 0`. Deleting a message that is not the oldest answers `63650063607`, an unknown id `63650063609`, an inadmissible type `63600063502`. With a type filter `Msgcnt` counts only that type.

**Poll message.** The mock produces `authinfo2notify` (to the sponsor when an AuthInfo2 is requested), `chprovauthinfo` (to the losing RegAcc after CHPROV) and `authinfoexpire` (to the sponsor when an AuthInfo1 runs out). The types `authinfo2delete`, `domaindelete`, `expire`, `expirewarning` and `contactdelete` can only be seeded:

```yaml
version: 1
now: 2026-01-01T00:00:00Z
queues:
  DENIC-1000042:
    - {id: m1, type: domaindelete, time: 2025-12-30T00:00:00Z, domain: a.de, ace: a.de}
    - {id: m2, type: expire, time: 2025-12-31T00:00:00Z, domain: b.de, ace: b.de}
    - {id: m3, type: expire, time: 2025-12-31T12:00:00Z, domain: c.de, ace: c.de}
```

**Source and confidence.** Ledger rows `Queue reads and deletes` (DENIC-29 handbook, HIGH), `Empty queue reply`, `Msgcnt with a type filter`, `authinfoexpire message` and `Seed-only queue types` (mock assumption, LOW). Documentation-based, not OT&E-verified. Sample: `TestSampleQueue` in [examples/rri/transit_queue_test.go](../examples/rri/transit_queue_test.go).

### DNSKEY

**Problem.** A client has to send and read back DNSKEY data on domains, and go-rriclient v1.26.0 has no typed DNSKEY field.

**Switch on.** Flag: `mock-rri-server --mode=stateful` (seed with `dnskey:` on a domain via `--seed-yaml`). Env var: `RRI_MOCK_MODE=stateful`. Go option: `rrimock.NewSimServer(t)` from `pkg/mock/rri`. eppmock option: `eppmock.RunRRI(ctx, eppmock.WithRRIStateful())`, image 1.5.0 or newer. Profile-file key: n/a, RRI has no profile files.

**Lifecycle defaults.** No. `--lifecycle-defaults` is an EPP option; the RRI mock has its own presets (`generic`, the default, and `denic-test`) selected with `--profile` / `RRI_MOCK_PROFILE`. The preset does not change DNSKEY handling.

**Request and response.** CREATE, UPDATE, CHHOLDER and CHPROV accept `DNSKEY` fields, which INFO returns. The mock checks the syntax (`flags protocol algorithm base64key`: protocol 3, a known algorithm, base64 key) and does not check DS records or the zone. An invalid value answers `66300068807` or `66300068803`; flags 256 are accepted with the warning `46000108827`. UPDATE replaces the keys wholesale. Build the field by hand (the adapter uses the literal field name `dnskey` for the `dnskeys` step parameter):

```go
fields.Add("dnskey", key) // go-rriclient v1.26.0 has no typed DNSKEY field
```

**Poll message.** None.

**Source and confidence.** Ledger rows `DNSKEY syntax`, `DNSKEY flags 256` (DENIC-29 handbook, MEDIUM) and `DNSKEY on INFO` (go-rriclient v1.26.0, MEDIUM). Documentation-based, not OT&E-verified. Sample: `TestSampleDnskey` in [examples/rri/dnskey_nis2_metrics_test.go](../examples/rri/dnskey_nis2_metrics_test.go).

### NIS 2 verification

**Problem.** A client has to read the NIS 2 `[VerificationInformation]` blocks that DENIC attaches to contacts.

**Switch on.** Flag: `mock-rri-server --mode=stateful` with `--seed-yaml`. Env var: `RRI_MOCK_MODE=stateful`, `RRI_MOCK_SEED_YAML`. Go option: `rrimock.NewSimServer(t, rrimock.WithSeedYAML(seed))` from `pkg/mock/rri`. eppmock option: `eppmock.RunRRI(ctx, eppmock.WithRRIStateful(), eppmock.WithAdmin())` then `RRIContainer.ResetWithSeed(ctx, seed)` (`eppmock.WithSeedYAML` is EPP only), image 1.5.0 or newer. Profile-file key: n/a, RRI has no profile files. The blocks are seed-only; they cannot be created through RRI commands in the mock.

**Lifecycle defaults.** No. `--lifecycle-defaults` is an EPP option; the RRI mock has its own presets (`generic`, the default, and `denic-test`) selected with `--profile` / `RRI_MOCK_PROFILE`. The preset does not change verification blocks.

**Request and response.** The blocks are shown in contact INFO for the owner and in the domain INFO holder blocks for the sponsor. `ExtractVerificationInformation` in go-rriclient reads them.

```yaml
version: 1
now: 2026-01-01T00:00:00Z
contacts:
  - handle: DENIC-1000042-P1
    regacc: DENIC-1000042
    type: PERSON
    name: Alice
    address: [Street 1]
    postalcode: "12345"
    city: Berlin
    countrycode: DE
    email: [a@example.net]
    verification:
      - verifiedclaim: [email, name]
        verificationresult: success
        verificationreference: ref-1
        verificationtimestamp: 2025-12-01T10:00:00Z
        verificationevidence: idcard
        verificationmethod: electronic_document
        trustframework: de_denic
```

**Poll message.** None.

**Source and confidence.** Ledger row `NIS 2 verification blocks` (DENIC-29 handbook; the placement in INFO is a mock assumption, LOW). Clock-driven verification deadlines are not modelled (RRI-F2). Documentation-based, not OT&E-verified. Sample: `TestSampleVerification` in [examples/rri/dnskey_nis2_metrics_test.go](../examples/rri/dnskey_nis2_metrics_test.go).

### Metrics

**Problem.** A client or CI job wants to see how many commands, logins and connections a test run produced.

**Switch on.** Flag: `mock-rri-server --mode=stateful` with `--admin-addr` (a non-loopback address needs `--admin-token`). Env var: `RRI_MOCK_MODE=stateful`, `RRI_MOCK_ADMIN_ADDR`, `RRI_MOCK_ADMIN_TOKEN`. Go option: `rrimock.NewSimServer(t, rrimock.WithAdmin(token))` from `pkg/mock/rri`. eppmock option: `eppmock.RunRRI(ctx, eppmock.WithRRIStateful(), eppmock.WithAdmin())`, image 1.5.0 or newer. Profile-file key: n/a, RRI has no profile files. `RRIContainer.Metrics(ctx)` fetches the text.

**Lifecycle defaults.** No. `--lifecycle-defaults` is an EPP option; the RRI mock has its own presets (`generic`, the default, and `denic-test`) selected with `--profile` / `RRI_MOCK_PROFILE`. Metrics are the same under both presets.

**Request and response.** `GET /metrics` with `Authorization: Bearer <token>` serves Prometheus text: `rri_mock_commands_total{action,result}`, `rri_mock_command_duration_seconds` (histogram), `rri_mock_logins_total{result}`, `rri_mock_connections_total`, `rri_mock_sessions_active`, `rri_mock_domains`, `rri_mock_queue_depth`, `rri_mock_clock_seconds` and `rri_mock_build_info`. A missing or wrong token is refused.

**Poll message.** None.

**Source and confidence.** Ledger row `Metrics series`: the series names are defined by the mock, not by DENIC, so there is no registry source and no confidence rating. Sample: `TestSampleMetrics` in [examples/rri/dnskey_nis2_metrics_test.go](../examples/rri/dnskey_nis2_metrics_test.go).

### eppmock helpers

`RRIContainer.AuthInfo2(ctx, domain)`, `RRIContainer.Metrics(ctx)` and `RRIContainer.Latency(ctx)` read the AuthInfo2 code, the metrics text and a latency snapshot from a running container. They need image 1.5.0 or newer and return an error on older images.

### Admin API

Start with `--admin-addr 127.0.0.1:8700` (a non-loopback address needs `--admin-token`). Requests use `Authorization: Bearer <token>` when a token is set.

| Route | Purpose |
|-------|---------|
| `GET /healthz` | Liveness, no auth |
| `POST /reset` | Back to the startup seed, or to the seed in the body (which becomes the new baseline). Global only; `?registrar=` answers 400 |
| `GET /state` | Current state as seed YAML/JSON |
| `GET /domains/{name}/authinfo2` | The AuthInfo2 code of a domain (token protected) |
| `GET /metrics` | Prometheus metrics (token protected) |
| `POST /clock/advance` | `{"duration":"36h"}` |
| `POST /clock/set` | `{"time":"2026-01-01T00:00:00Z"}` |
| `POST /settle` | Apply expiries that are due now |
| `PUT /policy` | `{"failing_nameservers":["ns.bad.example"],"failing_domains":[]}` |

```bash
A=http://127.0.0.1:8700
curl -X POST $A/reset
curl -X POST $A/clock/advance -d '{"duration":"25h"}'
curl $A/state
curl -X PUT $A/policy -d '{"failing_nameservers":["ns.bad.example"]}'
```

### Seed file

```yaml
version: 1
now: 2026-01-01T00:00:00Z
policy:
  failing_nameservers: [ns.bad.example]
contacts:
  - {handle: DENIC-1000-HOLDER, regacc: DENIC-1000, type: PERSON, name: Max Muster,
     address: [Hauptstr. 1], postalcode: "60311", city: Frankfurt, countrycode: DE, email: [max@example.de]}
domains:
  - name: example.de
    regacc: DENIC-1000
    holders: [DENIC-1000-HOLDER]
    nservers:
      - {host: ns1.example.net}
      - {host: ns2.example.net}
```

The same schema is returned by `GET /state`, so a state can be exported and loaded again. See [How-To: Seed and Reset](how-to-seed-and-reset.md#rri-mock-stateful).

### Mismatch fault

`--fault-mismatch=domain:info` (or `RRI_MOCK_FAULT_MISMATCH`, or `WithFaultMismatch`) makes successful CHECK and INFO answers carry a different name: `Domain`, `Domain-Ace` and `Handle` are swapped for `mismatch-<name>`. Failures, CREATE, UPDATE, CHHOLDER, DELETE and RESTORE are untouched. See [How-To: Fault Injection](how-to-fault-injection.md#rri-logical-mismatch).
