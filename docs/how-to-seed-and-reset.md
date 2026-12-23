# How-To: Seed, Reset and Control the Mock Registry

The stateful `mock-epp-server` can start from a prepared world (a seed file), return to that world on demand (reset) and be driven while it runs (clock, poll messages, server statuses) through an opt-in HTTP admin API.

Seeding and registry control apply to stateful mode. In stateless mode `--seed` is ignored with a warning. The admin API itself starts in every configuration (stateful, stateless, fault, strict auth); a route that needs a registry answers 409 with a reason. See [Admin routes by configuration](#admin-routes-by-configuration).

## Seed files

Start the server with `--seed seed.yaml` (or `EPP_MOCK_SEED=seed.yaml`). The file is YAML (JSON also works). Since v1.5.0 the seed can also be given as text with `--seed-yaml` / `EPP_MOCK_SEED_YAML` (inline YAML or base64, exclusive with `--seed`); see [Inline fault and seed settings](how-to-docker-mock.md#inline-fault-and-seed-settings-from-env-alone). A missing file, an unknown key or any validation error fails startup; every error is listed, one per line. Unknown keys are reported with file and line.

A complete small example (`cmd/mock-epp-server/testdata/seed-example.yaml`):

```yaml
contacts:
  - id: con1
    clID: reg-a
    postalInfo:
      - type: int
        name: Max Mustermann
        org: Example GmbH
        addr:
          street: ["Musterstrasse 1"]
          city: Berlin
          pc: "10115"
          cc: DE
    voice: "+49.301234567"
    email: max@example.com
  - id: con2
    clID: reg-b
    postalInfo:
      - type: int
        name: Erika Mustermann
        addr:
          city: Wien
          cc: AT
    email: erika@example.com
hosts:
  - name: ns1.a.example
    clID: reg-a
    addrs: ["192.0.2.1"]
domains:
  - name: a.example
    clID: reg-a
    crDate: "-6m"
    exDate: "+6m"
    authInfo: "********"
    registrant: con1
    contacts:
      - type: admin
        id: con1
      - type: tech
        id: con1
    ns: [ns1.a.example]
  - name: moving.example
    clID: reg-a
    registrant: con1
    authInfo: transfer-me
transfers:
  - domain: moving.example
    to: reg-b
    period: 1y
messages:
  - clID: reg-a
    qDate: "-1d"
    msg: Welcome to the mock registry
```

Run it:

```bash
mock-epp-server --seed seed.yaml --clock-start 2026-01-15T10:00:00Z
```

### Keys

Top level: `clock` (informational: `start`, `now`, `mode`; ignored on load), `contacts`, `hosts`, `domains`, `transfers`, `messages`.

| Section | Keys |
|---------|------|
| `contacts` | `id`, `clID`, `crID`, `upID`, `crDate`, `upDate`, `authInfo`, `statuses`, `postalInfo` (list of `type`, `name`, `org`, `addr` with `street`, `city`, `sp`, `pc`, `cc`), `voice`, `voiceExt`, `fax`, `faxExt`, `email`, `disclose` (`flag`, `elements` as list of `name`, `type`) |
| `hosts` | `name`, `clID`, `crID`, `upID`, `crDate`, `upDate`, `statuses`, `addrs` |
| `domains` | `name`, `clID`, `crID`, `upID`, `crDate`, `upDate`, `exDate`, `trDate`, `deleteAt`, `authInfo`, `statuses`, `registrant`, `contacts` (list of `type`, `id`), `ns` |
| `transfers` | `domain`, `to` (gaining registrar clID), `reDate`, `period` (`1y` to `10y`, or `12m` to `120m`; default `1y`) |
| `messages` | `id` (informational, ignored), `clID`, `qDate`, `msg`, `resData` (raw XML), `transfer` (`name`, `trStatus`, `reID`, `reDate`, `acID`, `acDate`, `exDate`) |

Defaults: `crDate` is the clock start; `exDate` is `crDate` plus one year; a transfer `reDate` and a message `qDate` are the clock start.

`authInfo: "********"` (or an empty authInfo) means "generate one". Generation uses the PRNG, so pass `--rand-seed` for reproducible values. Generated values are drawn contacts first, then domains, in file order.

Domains can also carry `dsData` (keyTag, alg, digestType, digest), `maxSigLife` and an `rgp` block (`status`, `resTime`, `pendingDeleteStart`, with `deleteAt` as the delete time). See [how-to-dnssec-and-rgp.md](how-to-dnssec-and-rgp.md#seeding) for the rules.

### Lifecycle keys

These optional keys carry the Phase 21 lifecycle state. Each needs the matching mode on the server, otherwise the seed fails validation.

| Where | Key | Needs | Meaning |
|---|---|---|---|
| `domains` | `grace` | `--rgp --grace` | List of `{type, end}` windows (`addPeriod`, `renewPeriod`, `autoRenewPeriod`, `transferPeriod`), one per type, not on a `pendingDelete` domain. `end` uses the seed date grammar. |
| `contacts` | `trDate` | `--contact-transfer` | Date of the last completed contact transfer; shown in `contact:info`. |
| top level | `contactTransfers` | `--contact-transfer` | Pending contact transfers: `{contact, to, reDate}`, the mirror of `transfers`. |
| `messages` | `panData` | none | `{name, result, date, clTRID, svTRID}` (the two TRIDs are optional) renders `domain:panData` instead of plain text. For a contact transfer message use `transfer.object: contact`. |
| `messages` | `ext` | none | XML placed in `<extension>` of the poll response; well-formed with bound prefixes, otherwise the seed is refused. See [how-to-polling.md](how-to-polling.md#enqueue-a-message-with-a-payload). |
| `domains` | `registryLock`, `registryLockOwned` | none | `registryLock: true` marks a registry lock; it needs `serverDeleteProhibited`, `serverTransferProhibited` and `serverUpdateProhibited` in `statuses`. `registryLockOwned` lists which of the three the lock added, so an unlock removes only those. See [how-to-polling.md](how-to-polling.md#registry-lock-and-suspension). |
| `domains` | `suspended`, `holdPreset` | none | `suspended: true` marks a suspension and needs `serverHold` in `statuses`; `holdPreset: true` means the `serverHold` was there before the suspension and a reinstatement keeps it. |
| `domains` | `case` | none | An open verification case: `{opened, deactivation, deletion, held, hold_added}` (`opened` defaults to the clock at load). `held` means the serverHold step has run and `hold_added` that the case added the hold, which must then be in `statuses`. Not allowed on a domain in pendingDelete, RGP or quarantine. `/state` writes it back. See [how-to-nicat-deletion.md](how-to-nicat-deletion.md#verification-cases). |
| `domains` | `nsAttr` | `--host-attr` | Inline nameservers, a list of `{name, addrs}` (RFC 5731 `hostAttr`); not together with `ns` on one domain. See [how-to-domains.md](how-to-domains.md#obj-09-inline-nameservers-hostattr). |
| `domains` | `withdrawn`, `zd` | `--profile nicat` | `withdrawn: true` marks a domain moved to the pseudo-registrar `nic.at` by the withdraw command, and needs `clID: nic.at`; `zd` is the stored zone-delete flag and needs `withdrawn`. See [how-to-nicat-deletion.md](how-to-nicat-deletion.md). |
| `transfers` | `ext`, `nackReason` | `--profile internetx` | `ext` is the domainrobot transfer payload `{ns, nsAttr, registrant, contacts, nsEntry}` applied when the transfer completes; `nackReason` (0 to 6) is the recorded reject reason. See [how-to-transfers.md](how-to-transfers.md). |
| top level | `pending` | none | Written by `/state` for pending actions (`--pending-actions`); accepted and ignored on load. Seeding pending actions is not supported. |

Derivation: with `--grace` and no `grace` key on a domain, an addPeriod is derived as crDate + add grace and a transferPeriod as trDate + transfer grace, in each case only while still in the future. renewPeriod and autoRenewPeriod are never derived. A domain whose exDate is already in the past is not changed at load; the first command replays its autorenew or expiry with the true event times, so it behaves the same as if the clock had run. `/state` export omits grace windows that have ended and writes pending contact transfers as `contactTransfers`, so exports load back as seeds. A server-initiated delete flag is not exported (see [how-to-dnssec-and-rgp.md](how-to-dnssec-and-rgp.md#grace-periods-and-expiry-opt-in)).

## Dates and offsets

A date is an absolute RFC 3339 instant, a plain `YYYY-MM-DD`, or a signed offset from the clock START (`--clock-start`), never from the wall clock "now". Unsigned relative values such as `30d` are rejected.

| Unit | Meaning | Example |
|------|---------|---------|
| `y` | years | `+1y` |
| `m` | MONTHS | `+30m` is 30 months |
| `mo` | months (alias of `m`) | `+6mo` |
| `d` | days | `-30d` |
| `h` | hours | `+36h` |
| `min` | minutes | `+90min` |

Anything else is parsed as a Go duration, where `m` means minutes: `+1h30m` is 90 minutes. Because a bare `m` suffix means months, write `+90min` (or `+1h30m`) for minutes. Month arithmetic clamps at month end, the same as renew.

## Validation

Validation is referential and syntactic only, not command policy, so a seed may describe states the commands would never produce.

Allowed: a single nameserver, `server*` statuses on domains, an `exDate` in the past, `pendingDelete` with `deleteAt`.

Rejected: `pendingTransfer`, `ok`, `inactive` or `linked` in `statuses` (they are derived; use `transfers:` for pending transfers), `server*` statuses on contacts or hosts, glue hosts whose parent domain is not seeded, `pendingDelete` combined with a `*DeleteProhibited` status, and references to contacts, hosts or domains that do not exist.

All errors are reported together.

## Pending transfers and messages

A seeded pending transfer does NOT enqueue a "Transfer requested." poll message. If your test polls for it, add the message under `messages:` yourself (see `transfer:` above). The auto-approval deadline of a seeded transfer is its `reDate` plus `--transfer-window`.

## State scopes

Under `registrar` and `connection` scope every new registry starts as a full copy of the seed, sponsored exactly as the seed says. Registrars therefore do not get isolated views of seeded objects: `reg-b` sees `reg-a`'s seeded domains (as a non-sponsor) in its own registry copy.

## Reset

Reset restores the startup state: seed objects and poll queues, the virtual clock (all advances and sets cleared), the svTRID counter (back to `mock-1`), ROID, message id and PRNG counters, strict-auth passwords, and it drops all per-registrar registries. Reset closes every open EPP connection, so clients must reconnect and log in again. A command already running finishes first; a command stuck in a long fault delay therefore delays Reset.

Reset also restores DS records and RGP state to the seed baseline.

A reset with a seed body replaces the baseline: later plain resets restore that new seed.

Reset also zeroes every response-fixture occurrence and sequence counter, so sequences start again at step 1; the fixture set itself is fixed at startup. See [how-to-fixtures.md](how-to-fixtures.md#reset).

## Clock control

Advance moves the clock forward only. Set may move it backwards, but effects already applied (expiries, purges, approvals) are not undone; use Reset to return to a clean state.

## Admin API

Enable the listener with `--admin-addr 127.0.0.1:8700` (`EPP_MOCK_ADMIN_ADDR`). Unset means nothing listens. A loopback address (`localhost`, `127.0.0.0/8`, `::1`) works with or without a token. Any other address, including `0.0.0.0`, requires `--admin-token` / `EPP_MOCK_ADMIN_TOKEN`; otherwise startup fails. Prefer the env var, since flags show up in process lists. The admin address must differ from `--addr`.

All endpoints except `/healthz` require `Authorization: Bearer <token>` when a token is set. Request bodies are limited to 1 MiB and unknown JSON fields are rejected. `POST /reset` restores registry state only: it does not clear the fault profile, use `DELETE /faults`. The Go client for these endpoints is [`pkg/mock/admin`](how-to-testcontainers.md#admin-client).

| Endpoint | Request | Success response |
|----------|---------|------------------|
| `GET /healthz` (no auth) | none | `200 {"status":"ok"}` |
| `POST /reset` | empty body, or a YAML/JSON seed (becomes the new baseline) | `200 {"status":"reset","now":"<RFC3339>"}` |
| `POST /clock/advance` | `{"duration":"36h"}` or `?by=+1y` (offset grammar; `m` is months) | `200 {"now":"<RFC3339>"}` |
| `POST /clock/set` | `{"time":"<RFC3339>"}` | `200 {"now":"<RFC3339>"}` |
| `GET /info` | none | `200 {"profile":"nicat","provenance":"documentation-based, not OT&E-verified","guess_rules":0,"rules":12}` (see [profiles](profiles/README.md)) |
| `GET /state[?registrar=ID]` | none | `200` seed-schema JSON with a `clock` block |
| `POST /poll/enqueue` | `{"registrar":"reg-a","msg":"text"}` | `200 {"registrar","id","qDate","msg"}` |
| `POST /poll/enqueue` (payload) | `{"registrar","msg","resData","ext","panData","transfer","qDate"}`, all but the first two optional | same response; 400 `invalid message XML: ...` for a bad payload |
| `POST /domain/lock`, `/domain/unlock`, `/domain/suspend`, `/domain/reinstate` | `{"registrar":"reg-a","domain":"a.example"}` | `200 {"registrar","domain","action"}`; 404 unknown domain; 409 wrong state, see [how-to-polling.md](how-to-polling.md#registry-lock-and-suspension) |
| `POST /domain/verification/open` | `{"registrar":"reg-a","domain":"a.example","deactivation":"21d","deletion":"30d"}`; each deadline is an RFC 3339 time or a `d`/`h`/`min` offset, both empty selects the profile defaults | `200 {"domain","opened","deactivation","deletion"}`; 400 no defaults or bad deadline; 404 unknown domain; 409 a case is already open, see [how-to-nicat-deletion.md](how-to-nicat-deletion.md#verification-cases) |
| `POST /domain/verification/report` | `{"registrar":"reg-a","domain":"a.example"}` | `200 {"registrar","domain","action"}`; 404 unknown domain or no open case |
| `POST /contacts/cleanup` | `{"registrar":"reg-a"}` or empty | `200 {"deleted":{"reg-a":["CC1"]}}` |
| `POST /pending/approve`, `/pending/deny` | `{"registrar":"reg-a","domain":"a.example"}` | `200 {"registrar","domain","action"}`; 404 when nothing is pending |
| `GET /faults` | none | `200` the active fault profile as JSON (YAML with `Accept: application/yaml`) |
| `PUT /faults` | a fault profile as YAML (default) or JSON (`Content-Type: application/json`), since v1.5.0 | `200` the stored profile; `400` names a bad key; `415` for another content type |
| `DELETE /faults` | none | `200` the now empty profile |
| `GET /ca.pem` | none | `200` the generated CA certificate in PEM; `404` with a fixed `--tls-cert` pair |
| `POST /settle` | none | `200 {"now":"<RFC3339>"}` |
| `GET /sessions` | none | `200` session counters (see [observability](observability.md#session-information)) |
| `PUT /auth/{clID}` | `{"password":"..."}` | `204` |
| `POST /reset?registrar=ID` | none | `204` |
| `POST /status` | `{"registrar":"...","domain":"a.example","status":"serverHold","op":"set"}` (`op` is `set` or `clear`) | `200 {"status":"ok"}` |

Status codes:

| Code | When |
|------|------|
| 200 | success |
| 400 | bad JSON, unknown or missing field, bad `op`, bad time, invalid offset, missing registrar (registrar scope), negative duration, invalid seed (`{"error":"invalid seed","details":[...]}`) |
| 401 | missing or wrong token |
| 404 | unknown domain |
| 405 | wrong method |
| 409 | stateless mode, connection scope (enqueue, status), status already set or not set, poll queue full, `strict auth is off` (`PUT /auth`), `per-registrar reset needs --state-scope registrar` |
| 413 | body over 1 MiB |
| 500 | internal error |

Examples:

```bash
export EPP_MOCK_ADMIN_TOKEN=change-me
A=http://127.0.0.1:8700
H="Authorization: Bearer $EPP_MOCK_ADMIN_TOKEN"

curl $A/healthz

# Reset to the startup seed, or to a new one
curl -X POST -H "$H" $A/reset
curl -X POST -H "$H" --data-binary @other-seed.yaml $A/reset

# Move the clock
curl -X POST -H "$H" -d '{"duration":"36h"}' $A/clock/advance
curl -X POST -H "$H" "$A/clock/advance?by=%2B1y"
curl -X POST -H "$H" -d '{"time":"2026-06-01T00:00:00Z"}' $A/clock/set

# Inspect the registry
curl -H "$H" $A/state
curl -H "$H" "$A/state?registrar=reg-a"

# Queue a poll message and set a server status (the body may also carry resData, ext, panData, transfer and qDate)
curl -X POST -H "$H" -d '{"registrar":"reg-a","msg":"Maintenance window"}' $A/poll/enqueue
curl -X POST -H "$H" -d '{"domain":"a.example","status":"serverHold","op":"set"}' $A/status
```

### State dump and round trip

`GET /state` masks every authInfo as `********`. The dump uses the seed schema, so it can be fed straight back as a seed, and masked values regenerate:

```bash
curl -H "$H" $A/state > snap.json
curl -X POST -H "$H" --data-binary @snap.json $A/reset
```

`/state` never applies lazy expiry, so a pending transfer past its deadline still shows as pending until a command touches it.

### Scope targeting

Under `--state-scope registrar`, `/state`, `/poll/enqueue` and `/status` take a `registrar` (query parameter for `GET /state`, JSON field otherwise) naming the login ID whose registry is addressed; omitting it is a 400. Under `connection` scope the registries are per connection, so `/poll/enqueue` and `/status` answer 409, and `GET /state` returns 200 with only the `clock` block.

### Admin routes by configuration

| Routes | Works in |
|---|---|
| `GET /healthz`, `GET /info`, `GET /metrics`, `GET /sessions`, `/faults`, `GET /ca.pem`, `PUT /auth/{clID}` | every configuration (`PUT /auth` answers 409 `strict auth is off` without strict auth) |
| `POST /reset`, `GET /state`, `POST /settle`, `POST /poll/enqueue`, `POST /status`, the clock routes | stateful mode; stateless answers 409 with a reason, exactly as in v1.4 |

In connection scope `GET /state` answers 200 with the clock block only. Needs image >= 1.5.0 for the routes added in v1.5 (MOCK-13).

### Reset one registrar

**Problem.** A full reset closes every connection, so parallel registrar tests cannot share one server. (STATE-07)

**Switch on.** Flag: `--state-scope registrar` (the reset itself needs no new flag). Env var: `EPP_MOCK_STATE_SCOPE=registrar`. Go option: `epp.WithStateScope("registrar")` in pkg/mock/epp, then `sim.ResetRegistrar(id)`. eppmock option: `eppmock.WithStateScope(...)` and `ResetRegistrar(ctx, registrar)` on the container (image 1.5.0 or newer, with `eppmock.WithAdmin()`). Profile-file key: n/a.

**Lifecycle defaults.** No. The reset rebuilds the registrar's registry from the startup seed whether or not `--lifecycle-defaults` is on.

**Request and response.** `POST /reset?registrar=reg-a` answers `204`. It answers `409 per-registrar reset needs --state-scope registrar` in any other scope and `400` when a seed body is sent with it. A registrar that never logged in is a `204` no-op. Only that registrar's registry and sessions are closed and rebuilt from the seed; the fault profile and other registrars are untouched. The login's password returns to its configured value and svTRID numbering continues.

**Poll message.** None.

**Source and confidence.** No ledger rule; this is a mock control feature, not registry behaviour. Sample: `TestResetOneRegistrarBesideParallel` in `examples/admin/registrar_reset_test.go`.


```go
sim := eppmock.NewSimServer(t, eppmock.WithStateScope("registrar"))
// reg-a and reg-b are logged in on separate connections
err := sim.ResetRegistrar("reg-a") // reg-a's registry and sessions only
// reg-b keeps its session and its data
```

With a container, `ResetRegistrar(ctx, "reg-a")` needs image >= 1.5.0.

### Change a password at runtime

**Problem.** Tests for password rotation and failed logins need to change a credential without restarting. (MOCK-13)

**Switch on.** Flag: `--admin-addr` for the admin API (works on any configuration) and `--auth strict` for passwords. Env var: `EPP_MOCK_ADMIN_ADDR`, `EPP_MOCK_AUTH=strict`. Go option: `epp.WithAdmin(token)` and `epp.WithStrictAuth(users)` in pkg/mock/epp. eppmock option: `eppmock.WithAdmin()` (image 1.5.0 or newer) and `SetPassword(ctx, clID, password)` on the container. Profile-file key: n/a.

**Lifecycle defaults.** No.

**Request and response.** `PUT /auth/{clID}` with `{"password":"..."}` answers `204`; without strict auth it answers `409 strict auth is off`. The change applies at the next login. A full reset restores the configured passwords and drops added logins. Passwords never appear in responses or logs.

**Poll message.** None.

**Source and confidence.** No ledger rule; mock control feature. Sample: `examples/admin/admin_everywhere_test.go`.


```go
c := admin.New(sim.AdminURL(), "")
err := c.SetPassword(ctx, "reg-a", "pw-new") // old password now fails with 2200
err = c.Reset(ctx)                           // restores the startup password
```

The admin client works on every configuration:

```go
c := admin.New(sim.AdminURL(), "")
info, err := c.Sessions(ctx) // works on every configuration
_, err = c.Settle(ctx)
```

### Settle

**Problem.** A transfer auto-approval or lifecycle event is due after a clock move, and a test wants the state now without sending a dummy command. (LIFE-10)

**Switch on.** Flag: `--admin-addr` for the route, with `--transfer-window` (default 15s) or the lifecycle flags that make events due. Env var: `EPP_MOCK_ADMIN_ADDR`, `EPP_MOCK_TRANSFER_WINDOW`. Go option: `epp.WithAdmin(token)` and `sim.Settle()` in pkg/mock/epp. eppmock option: `eppmock.WithAdmin()` and `Settle(ctx)` on the container (image 1.5.0 or newer). Profile-file key: n/a.

**Lifecycle defaults.** Yes, in effect: settling applies whatever the lifecycle options and `--lifecycle-defaults` made due; with none of them on there is nothing to settle. `Advance`, `AdvanceBy` and `SetClock` settle by themselves whenever a transfer window (the CLI default of 15s included) or a lifecycle option is on. `POST /settle` applies due events explicitly, which the running clock needs because nothing moves eagerly.

**Request and response.** `POST /settle` answers `200 {"now":"<RFC3339>"}` and `409` in stateless mode. In process it is `Settle()`; with a container `epp.Settle(ctx)` (image >= 1.5.0). It covers live per-connection registries only.

**Poll message.** Settling can queue the messages the due events produce: a transfer auto-approval notice, and the expiry, purge and similar events when `--poll-events` is on.

**Source and confidence.** No ledger rule of its own; the events follow the transfer and lifecycle rules of the active profile. Sample: `TestEagerSettleNoDummyCommand` in `examples/admin/eager_settle_test.go`.


```go
sim := eppmock.NewSimServer(t, eppmock.WithTransferWindow(15*time.Second))
// ... registrar B requests the transfer ...
_, err := sim.Advance(15 * time.Second) // approves it now, no dummy command needed
st, _ := sim.State("")
d, _ := st.Domain("moved.test") // d.ClID == "reg-b"
```

### Look up one object in State

**Problem.** Tests only need one domain, contact or host, not a scan of the dump. (MOCK-12)

**Switch on.** Flag: n/a. Env var: n/a. Go option: none needed; `sim.State(registrar)` returns a `State` with `Domain`, `Contact` and `Host` in pkg/mock/epp. eppmock option: n/a, use the container methods `LookupDomain`, `LookupContact` and `LookupHost` (image 1.5.0 or newer, with `eppmock.WithAdmin()`). Profile-file key: n/a.

**Lifecycle defaults.** No.

**Request and response.** `Domain(name)`, `Contact(id)` and `Host(name)` return `(obj, ok)`. Domain and host names are case-insensitive and a trailing dot is ignored; contact ids are exact.

```go
st, _ := sim.State("")
d, ok := st.Domain("EXAMPLE.test.") // case-insensitive, trailing dot ignored
c, ok := st.Contact("CON1")           // contact ids are exact
h, ok := st.Host("NS1.example.test")
```

With eppmock, `raw, found, err := c.LookupDomain(ctx, "reg-a", "EXAMPLE.test.")` (also `LookupContact` and `LookupHost`) does the same against a running container; see `TestSampleStateLookup` in `testcontainers/eppmock/samples_docker_test.go`. The object comes back as raw JSON. It needs image 1.5.0 or newer.

**Poll message.** None.

**Source and confidence.** No ledger rule; mock control feature. Sample: `TestStateLookup` in `examples/admin/state_lookup_test.go`.

## RRI mock (stateful)

The stateful RRI mock (`mock-rri-server --mode=stateful`, see [How-To: DENIC RRI](how-to-denic-rri.md#stateful-mode)) takes a seed and an admin API like the EPP mock, with its own schema. All of it is documentation-based, not OT&E-verified.

```yaml
version: 1
now: 2026-01-01T00:00:00Z        # optional virtual clock start
policy:
  failing_nameservers: [ns.bad.example]
  failing_domains: []
contacts:
  - {handle: DENIC-1000-HOLDER, regacc: DENIC-1000, type: PERSON, name: Max Muster,
     address: [Hauptstr. 1], postalcode: "60311", city: Frankfurt, countrycode: DE, email: [max@example.de]}
domains:
  - name: example.de
    regacc: DENIC-1000
    holders: [DENIC-1000-HOLDER]
    nservers: [{host: ns1.example.net}, {host: ns2.example.net}]
  - name: broken.de
    regacc: DENIC-1000
    holders: [DENIC-1000-HOLDER]
    status: failed
    failed_deadline: 2026-01-08T00:00:00Z
```

A seed can also carry a per-RegAcc queue, DNSKEYs, the TRANSIT flag and NIS 2 verification blocks (documentation-based, not OT&E-verified):

```yaml
queues:
  DENIC-1000:
    - {id: 0b9d6c1e-0000-4000-8000-000000000001, type: expirewarning, time: 2026-01-01T00:00:00Z, domain: example.de}
domains:
  - name: example.de
    regacc: DENIC-1000
    holders: [DENIC-1000-HOLDER]
    nservers: [{host: ns1.example.net}, {host: ns2.example.net}]
    dnskey: ["257 3 8 AAAABBBBCCCCDDDDEEEEFFFF"]
    transit: false
contacts:
  - handle: DENIC-1000-HOLDER
    regacc: DENIC-1000
    type: PERSON
    verification:
      - {verifiedclaim: [name], verificationresult: success, verificationreference: REF-1,
         verificationtimestamp: 2026-01-01T00:00:00Z, verificationevidence: passport,
         verificationmethod: physical_document, trustframework: de_denic}
```

Domain `status` is `connect`, `failed` (needs `failed_deadline`) or `redemptionPeriod` (needs `redemption_end` and `deleted_by`). Users and passwords are not part of a seed.

```bash
A=http://127.0.0.1:8700
curl -X POST $A/reset                          # back to the startup seed
curl -X POST $A/reset --data-binary @seed.yaml # new baseline
curl $A/state > state.yaml                     # export; POST it back to /reset to round trip
curl -X POST $A/clock/advance -d '{"duration":"25h"}'
curl -X POST $A/clock/set -d '{"time":"2026-02-01T00:00:00Z"}'
curl -X PUT $A/policy -d '{"failing_nameservers":["ns.bad.example"],"failing_domains":[]}'
```

`PUT /policy` replaces both lists at once; the Go client method is `pkg/mock/admin` `SetPolicy`. Reset is global only: `POST /reset?registrar=ID` answers 400. A non-loopback `--admin-addr` needs `--admin-token`.

## In-process Go tests

`epp.NewSimServer` (package `pkg/mock/epp`) runs the stateful simulator inside your test process, over the same mutual-TLS test CA as `NewMockEPPServer`. It runs alongside `NewMockEPPServer`; use the scripted mock when you want canned frames and the sim when you want real registry behaviour. Shutdown is automatic through `t.Cleanup`.

```go
func TestRenewReachesExpiry(t *testing.T) {
	sim := epp_mock.NewSimServer(t, epp_mock.WithSeedYAML([]byte(`
contacts:
  - id: reg1
    clID: u
    postalInfo:
      - {type: int, name: Reg One, addr: {city: Vienna, cc: AT}}
    email: reg@example.test
domains:
  - name: a.example
    clID: u
    registrant: reg1
    authInfo: seedAuth1
`)))

	clientCert, err := epp_mock.GenerateClientCert(sim.CAKey, sim.CACert)
	require.NoError(t, err)
	tlsCfg := &tls.Config{Certificates: []tls.Certificate{clientCert}, RootCAs: sim.ClientPool, ServerName: "127.0.0.1"}

	host, portStr, _ := net.SplitHostPort(sim.Addr())
	port, _ := strconv.Atoi(portStr)
	cfg := config.RegistrarConfig{Host: host, Port: port, Username: "u", Password: "p"}

	connect := func(t *testing.T) *epp.GenericEPPAdapter {
		a, err := epp.NewGenericEPPAdapter("internetx", cfg, epp.WithTLSConfig(tlsCfg))
		require.NoError(t, err)
		t.Cleanup(func() { _ = a.Close() })
		require.NoError(t, a.Login(context.Background()))
		return a
	}

	t.Run("expiry", func(t *testing.T) {
		a := connect(t)
		_, err := sim.AdvanceBy("+1y") // move the virtual clock
		require.NoError(t, err)
		info, err := a.InfoDomain(context.Background(), "a.example")
		require.NoError(t, err)
		assert.Equal(t, "a.example", info.Name)
	})

	// Reset restores the seed and the clock, and closes every connection: reconnect afterwards.
	require.NoError(t, sim.Reset())
	t.Run("fresh", func(t *testing.T) {
		a := connect(t)
		_, err := a.InfoDomain(context.Background(), "a.example")
		require.NoError(t, err)
	})
}
```

### Options and defaults

| Option | Default |
|---|---|
| `WithSeedFile(path)` / `WithSeedYAML(data)` | empty registry |
| `WithClockStart(t)` | 2026-01-01T00:00:00Z, frozen |
| `WithRunningClock()` | off (clock only moves via `Advance*`/`SetClock`) |
| `WithStateScope(scope)` | `global` (also `registrar`, `connection`) |
| `WithStrictAuth(users)` | permissive login |
| `WithTransferWindow(d)` | 0 (no auto-approval) |
| `WithDeleteGrace(d)` | 0 (immediate delete) |
| `WithRandSeed(n)` | 0 |
| `WithPollPiggyback()` | off |
| `WithServedTLDs(zones...)` | all |
| `WithIdleTimeout(d)` | 30s |

**Library vs CLI transfer window.** The library default is 0: `eppsim.Config.TransferWindow` and `NewSimServer` leave a transfer pending until it is approved or rejected (the `nicat` profile completes immediately). The CLI `-transfer-window` default is 15s. The constants `eppsim.DefaultTransferWindow` and `epp.DefaultTransferWindow` (15s) let library users match the CLI with `epp.WithTransferWindow(epp.DefaultTransferWindow)`. `NewSimServer` with `WithReplayStrict` fails the test when no `WithReplayFile` source is given, like the CLI.

| `WithFaultProfile(p)` | none |
| `WithAdmin(token)` | no admin listener (see `AdminURL()`) |
| `WithLogger(f)` / `WithLogOutput(w)` | stderr (see [observability](observability.md#routing-logs)) |

These library defaults differ from the `mock-epp-server` CLI (frozen clock, 30s idle timeout, rand seed 0). An invalid option or seed fails the test with `t.Fatal`.

### Control methods

`Addr`, `AdminURL`, `Reset`, `ResetWithSeed`, `ResetRegistrar`, `Settle`, `Sessions`, `Now`, `Advance`, `AdvanceBy`, `SetClock`, `Enqueue`, `SetServerStatus`, `ClearServerStatus`, `State`, and the fields `ClientPool`, `CAKey`, `CACert`.

### Running conformance scenarios against the sim

The YAML scenarios in `scenarios/conformance` run unchanged through the real adapter. Use a fresh sim per scenario so no run-ID prefix is needed:

```go
runner.RunScenarioWithOptions(t, "domain_lifecycle.yaml", adapter,
	runner.Options{NoRunIDPrefix: true, ResultName: "domain_lifecycle (sim)"})
```

A step that legitimately differs between a scripted and a stateful server can accept several result codes with `expect.codes: [1000, 2301]` (mutually exclusive with `code`). See `scenarios/conformance/sim_test.go` for the seeds each scenario needs.

## From Go tests (Testcontainers)

The `testcontainers/eppmock` module copies one host seed file into the container (`/etc/epp-mock/seed.yaml`, passed as `--seed`) and `Reset` restores that seed through the admin API:

```go
epp, err := eppmock.RunEPP(ctx,
	eppmock.WithSeed("testdata/seed.yaml"),
	eppmock.WithAdmin(), // admin listener on a mapped port, random token passed by env
)
if err != nil { t.Fatal(err) }
testcontainers.CleanupContainer(t, epp)
// ... run a test that changes state ...
if err := epp.Reset(ctx); err != nil { t.Fatal(err) } // back to the seed
```

`WithSeed` takes exactly one file. See [SECURITY.md](../SECURITY.md#admin-listener) for how the token is handled.
