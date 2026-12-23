# How-To: Domains

This guide explains how to test domain lifecycle operations using the EPP Test Framework. It is anchored to the `domain_lifecycle` conformance scenario (`scenarios/conformance/domain_lifecycle.yaml`), which exercises the full RFC 5731 §3.2 operation set: check, create, info, update, renew, transfer, and delete.

See [Getting Started](getting-started.md) for setup instructions and [Config Reference](config-reference.md) for credential configuration.

## Registrar Interface Methods

The `Registrar` interface exposes domain operations through `DomainManager`, which composes three sub-interfaces:

| Method | Sub-interface | Description |
|--------|--------------|-------------|
| `CheckDomain(ctx, names...)` | `DomainChecker` | Reports availability for one or more names |
| `InfoDomain(ctx, name)` | `DomainReader` | Returns the full domain object |
| `CreateDomain(ctx, req)` | `DomainWriter` | Registers a new domain |
| `UpdateDomain(ctx, req)` | `DomainWriter` | Adds/removes nameservers, contacts, statuses |
| `DeleteDomain(ctx, name)` | `DomainWriter` | Removes a domain object |
| `RenewDomain(ctx, name, years)` | `DomainWriter` | Extends the registration period |
| `TransferDomain(ctx, req)` | `DomainWriter` | Initiates, approves, cancels, rejects, or queries a transfer |

All methods accept `context.Context` as the first argument for timeout and cancellation.

## Conformance Scenario

The `domain_lifecycle` scenario (`scenarios/conformance/domain_lifecycle.yaml`) runs against `internetx`, `nicat`, and `eurid`. It first creates a contact to use as registrant, then exercises the full domain operation sequence:

```yaml
name: domain_lifecycle
rfc: "RFC 5731 §3.2"
matrix: [internetx, nicat, eurid]

steps:
  - name: check
    op: check_domain
    params:
      names: [conformance.example]
    expect:
      code: 1000
      fields:
        available: true

  - name: create_contact
    op: create_contact
    params:
      name: "Test User"
      email: "test@example.com"
      auth_info: "authTest123"
    expect:
      code: 1000

  - name: create
    op: create_domain
    params:
      name: conformance.example
      registrant: "${create_contact.ID}"
      period: 1
      auth_info: "domAuth99"
    expect:
      code: 1000

  - name: info
    op: info_domain
    params:
      name: conformance.example
    expect:
      code: 1000
      fields:
        Name: conformance.example

  - name: update
    op: update_domain
    params:
      name: conformance.example
      add_statuses: [clientHold]
    expect:
      code: 1000

  - name: renew
    op: renew_domain
    params:
      name: conformance.example
      years: 1
    expect:
      code: 1000

  - name: transfer
    op: transfer_domain
    params:
      name: conformance.example
      op: query
    expect:
      code: 1000

  - name: delete
    op: delete_domain
    params:
      name: conformance.example
    expect:
      code: 1000

overrides:
  nicat:
    steps:
      create:
        params:
          extensions:
            verification_level: owner
```

### Variable Interpolation

The `${create_contact.ID}` token in the `create` step is resolved at runtime from the result of the `create_contact` step. The runner captures each step's result after execution; subsequent steps can reference any captured field using `${step_name.FieldName}` syntax.

### Per-Registrar Overrides

The `overrides.nicat.steps.create` block deep-merges additional params onto the base `create` step when running against NiCAT. The `verification_level: owner` extension is required by NiCAT's `at-ext-verification-1.0` extension but ignored by other registrars.

### Schema Validation

A scenario can switch on client-side XSD validation of the frames the Go client sends and receives:

```yaml
validate: warn            # off | warn | reject, both directions
# or per direction:
# validate: {requests: reject, responses: warn}
overrides:
  nicat:
    validate: off         # real registrars deviate; override per registrar
```

Without `validate:` the client behaves exactly as before. In `warn` mode violations are listed per step in the report (text, JSON, JUnit `system-out`); in `reject` mode a schema-invalid request is never written and the step fails with a `*registrar.SchemaError`. In Go code use `epp.WithValidation(registrar.Validation{})` (warn) or `registrar.Validation{Requests: registrar.ValidateReject}`.

## What to Assert

**`check_domain`** — Assert `code: 1000` and `available: true` for a domain that should not exist yet. If the domain already exists from a previous failed test run, the runner's automatic cleanup (via `t.Cleanup`) will delete it at the end. You can also assert `available: false` for a known-registered domain.

**`create_domain`** — Assert `code: 1000`. The runner automatically registers a cleanup closure that calls `DeleteDomain` when the test ends, so test isolation is maintained even if later steps fail.

**`info_domain`** — Assert `code: 1000` and check specific fields: `Name` (the FQDN), `ROID` (registry object ID), `Status` values. Field comparison is case-insensitive.

**`update_domain`** — Assert `code: 1000`. If you add a status like `clientHold`, you can verify it with a subsequent `info_domain` step and `fields: Status: clientHold`.

**`renew_domain`** — Assert `code: 1000`. The response carries the new expiry date in the `ExpiryDate` field.

**`transfer_domain`** — For `op: query`, assert `code: 1000`. For `op: request` (DENIC TRANSIT), see [How-To: DENIC RRI](how-to-denic-rri.md).

**`delete_domain`** — Assert `code: 1000`. After deletion, a subsequent `check_domain` should return `available: true`.

## Running the Scenario

```sh
# Unit test (mock server, offline)
go test -tags unit -run TestDomainLifecycle ./scenarios/conformance/

# Integration test against a specific registrar (requires credentials)
EPP_REGISTRARS_INTERNETX_PASSWORD=secret \
  go test -tags integration -run TestDomainLifecycle/internetx ./scenarios/conformance/
```

For the full matrix, use `runner.RunMatrix` in your test file:

```go
// regs maps each registrar name to its adapter, e.g.
// map[string]registrar.Registrar{"internetx": ix, "nicat": nc, "eurid": eu}.
// Each subtest runs only if its key appears in the scenario's matrix: list.
func TestDomainLifecycle(t *testing.T) {
    runner.RunMatrix(t, "domain_lifecycle.yaml", regs)
}
```

## Domain lifecycle on the stateful mock server

The mock server (default `--mode=stateful`) keeps real domain, contact and host state. The rules below are what it enforces; result codes are listed in [result-codes.md](result-codes.md). `domain:transfer` arrives in Phase 11.

### Creating objects in order

Create the contact first, then any hosts, then the domain. A domain needs a registrant and either no nameservers or 2 to 13 `hostObj` nameservers; `hostAttr` is refused with 2102, and unknown registrant, contacts or hosts give 2303.

```xml
<domain:create xmlns:domain="urn:ietf:params:xml:ns:domain-1.0">
  <domain:name>example.com</domain:name>
  <domain:period unit="y">1</domain:period>
  <domain:ns>
    <domain:hostObj>ns1.example.net</domain:hostObj>
    <domain:hostObj>ns2.example.net</domain:hostObj>
  </domain:ns>
  <domain:registrant>reg-1</domain:registrant>
  <domain:authInfo><domain:pw>secret</domain:pw></domain:authInfo>
</domain:create>
```

Subordinate hosts (`ns1.example.com` under `example.com`) need their parent domain and an address. Create the domain without nameservers, create `ns1.example.com` with an address, then update the domain to add it.

### What domain:info returns

Elements appear in this order: name, roid, status, registrant, contact, ns, host, clID, crID, crDate, upID and upDate (after the first update or renew), exDate, authInfo. authInfo is returned to the sponsoring registrar, or to anyone supplying the correct authInfo; a wrong one gives 2202. When the domain has DS records the response also carries a `secDNS:infData` extension, and during RGP an `rgp:infData` extension; see [how-to-dnssec-and-rgp.md](how-to-dnssec-and-rgp.md). The `hosts` attribute on `domain:name` is `all` (default, nameservers plus subordinate hosts), `del` (nameservers only), `sub` (subordinate hosts only) or `none`.

### Statuses

`ok` and `inactive` are derived: `inactive` when the domain has no nameservers, otherwise `ok`. Client statuses (`clientUpdateProhibited`, `clientDeleteProhibited`, `clientRenewProhibited`, `clientHold`, ...) can be added and removed with update; a prohibition blocks the matching command with 2304, but an update that removes `clientUpdateProhibited` is allowed. Server statuses are set only through the in-process API (`SetServerStatus`/`ClearServerStatus`) until Phase 12; `serverUpdateProhibited` blocks every update, including one that would remove a server status. Clients cannot add or remove `ok`, `inactive`, `linked`, `pendingDelete` or server statuses (2306). A `pendingDelete` domain refuses update, renew and delete with 2304.

### Renew

```xml
<domain:renew xmlns:domain="urn:ietf:params:xml:ns:domain-1.0">
  <domain:name>example.com</domain:name>
  <domain:curExpDate>2027-01-15</domain:curExpDate>
  <domain:period unit="y">1</domain:period>
</domain:renew>
```

`curExpDate` is required (2003 when missing) and must match the current expiry date (2306 otherwise). The period is 1-10 years or 12-120 months, and the new expiry may not be more than 10 years after the current virtual time (2306). Dates clamp to month end: Feb 29 + 1 year = Feb 28, and renewing monthly drifts (Jan 31 -> Feb 28 -> Mar 28). A renew sets upID and upDate.

### Delete

A domain with subordinate hosts cannot be deleted (2305, extValue names the first host). With `--delete-grace=0` (default) delete answers 1000 and the domain is gone. With a positive grace, delete answers 1001 and the domain becomes `pendingDelete`: info and check still work, update, renew and delete give 2304, and the domain is purged once the virtual clock passes the delete time plus the grace (the purge runs on the next command). A `pendingDelete` domain keeps its contact and host references, so those stay `linked` until the purge. With `--rgp` the delete instead starts the RFC 3915 redemption grace period and the domain can be restored; see [how-to-dnssec-and-rgp.md](how-to-dnssec-and-rgp.md).

### Linked contacts and hosts

`linked` appears on a contact or host automatically while any domain references it (as registrant, contact or nameserver) and disappears when the last reference goes; it can appear alongside `ok`. Deleting a referenced contact or host gives 2305 and extValue names the first referencing domain. Renaming a host is reflected in the `ns` list of domain info for every domain that uses it.

### Transfer

A registrar other than the sponsor requests a transfer with `domain:transfer op="request"` and the domain's authInfo. The optional period defaults to 1 year.

- Request answers 1001 and the domain gets `pendingTransfer`. Errors: 2202 wrong authInfo, 2003 missing authInfo, 2106 the requester already sponsors the domain, 2300 a transfer is already pending, 2304 the domain is transfer-prohibited or in `pendingDelete`, 2306 a bad period or more than 10 years.
- While a transfer is pending, update, renew and delete by the sponsor answer 2304, and `ok` is not shown in the statuses.
- The sponsor approves or rejects. The requester cancels. Either party can query (the pending record, or the last record afterwards). Anyone else gets 2201. 2301 means nothing is pending, or the domain was never transferred.
- Every successful transfer response carries `domain:trnData`: 1001 for the request, 1000 for approve, reject, cancel and query. A missing or unknown op answers 2001.
- Completion moves `clID` to the requester, sets `trDate`, and extends `exDate` by the period using the renew month-end rules. Subordinate hosts move with the domain. authInfo is regenerated and only the new sponsor sees it. Statuses are kept and contacts do not move.
- Reject and cancel only clear `pendingTransfer`.
- Auto-approval happens after `--transfer-window` (default 15s, `0` disables) on the virtual clock. It is applied when the clock moves (`Advance`, `AdvanceBy`, `SetClock`, or `POST /settle` with the running clock) and at the next command, with acDate, trDate and qDate equal to request time + window. While the window is 0, the pending acDate equals reDate.
- `contact:transfer` and `host:transfer` answer 2101, because the registry does not support them.
- The internetx profile also takes a `domainrobot:domaintransfer` payload on the request and a `nackReason` on reject: see [how-to-transfers.md](how-to-transfers.md).
- With the default frozen clock the window only elapses when the clock is advanced. Use `--clock=running` to make the virtual clock follow real time so auto-approval happens without clock control (Phase 12 adds clock control over the admin interface).

Transfers between two registrars need `--state-scope=global`. Each step also queues a poll message, see [how-to-polling.md](how-to-polling.md#poll-queue-on-the-stateful-mock-server).

### OBJ-09: inline nameservers (hostAttr)

**Problem.** Some registries (and clients) put nameserver names and glue addresses straight into `domain:create` and `domain:update` instead of creating hosts first. The generic mock answered 2102 for `domain:hostAttr`.

**Switch on.** Flag `--host-attr` (off by default). Env var `EPP_MOCK_HOST_ATTR` (`true` or `false`). Go option `epp.WithHostAttr()` in `pkg/mock/epp`. eppmock option `eppmock.WithHostAttr()` (image 1.5.0 or newer). Profile-file key `defaults: host_attr: true`, see [profile-files.md](profile-files.md). Precedence is the usual one: flag, env var or option, then the profile file, then the built-in set, then off. The startup log shows the source on the `lifecycle: host-attr=` line.

**Lifecycle defaults.** Yes, `--lifecycle-defaults` turns it on for `nicat` and `internetx`. It stays off for `eurid`, on purpose: EURid uses hostObj and nsgroup and there is no hostAttr evidence for it. With the switch off, a `hostAttr` create or update answers 2102 with the reason "hostAttr is not supported; create the host and use hostObj", exactly as before.

**Request and response.** The nameserver list in `domain:create`, and the same list as `domain:info` returns it:

```xml
<domain:ns><domain:hostAttr><domain:hostName>ns1.attr.example</domain:hostName><domain:hostAddr ip="v4">192.0.2.1</domain:hostAddr><domain:hostAddr ip="v6">2001:db8::1</domain:hostAddr></domain:hostAttr><domain:hostAttr><domain:hostName>ns2.other.net</domain:hostName></domain:hostAttr></domain:ns>
```

The nameservers are stored on the domain (no host objects are created and no host `linked` status appears), listed by name, and `hosts="none"` and `hosts="sub"` leave them out of info as for hostObj. Seed them with `nsAttr` and read them back from `/state`. The statuses follow the same count rule as hostObj: none gives `inactive`.

Rules (mock behaviour, confidence `guess`):

- One form per domain. RFC 5731 section 1.1 says a server should use one form consistently; the mock deliberately accepts both `hostObj` and `hostAttr` so clients can exercise either, but never on the same domain. Mixing them in one create, or adding the other form on update, answers 2306.
- A nameserver name below the domain being created or updated is glue and needs at least one address; without one the answer is 2306. Other names take no address.
- The count rule is the hostObj one: 0 or 2 to 13 nameservers.
- Removal is by name: `domain:rem` with `hostAttr` removes the entry with that name whatever addresses are given, and a name that is not set answers 2303.

| Code | Cause |
|---|---|
| 1000 | Created, updated |
| 2102 | `hostAttr` while the option is off |
| 2306 | Mixed forms on one domain, glue without an address, wrong count, duplicate name |
| 2303 | `rem` of a name that is not set |

**Poll message.** None.

**Source and confidence.** Ledger rules `nicat.hostattr.default`, `internetx.hostattr.default` and `eurid.hostattr.default`, confidence `guess`. Source: RFC 5731 `domain:ns`; no registry source was found for nic.at or InterNetX, so whether they take hostAttr is a guess. EURid stays off: it uses hostObj and nsgroup and there is no hostAttr evidence for it. Samples: `TestHostAttr_CreateInfoUpdate`, `TestHostAttr_OffAnswers2102`, `TestHostAttr_LifecycleDefaults` in [`examples/admin/nicat_internetx_hostattr_test.go`](../examples/admin/nicat_internetx_hostattr_test.go).
