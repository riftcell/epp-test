# How to test DNSSEC and the redemption grace period

The stateful mock server (`mock-epp-server` and `epp.NewSimServer`) supports DNSSEC DS records (RFC 5910, `secDNS-1.1`) and the redemption grace period (RFC 3915, `rgp-1.0`). DNSSEC is always on. RGP is opt-in. Both use the same virtual clock as the rest of the stateful mock; see [how-to-seed-and-reset.md](how-to-seed-and-reset.md#clock-control).

## DNSSEC (secDNS-1.1)

The stateful greeting advertises `urn:ietf:params:xml:ns:secDNS-1.1` in `svcExtension`, and login accepts it. Only `dsData` is supported. `keyData` is rejected with 2102.

Create a domain with a DS record:

```xml
<command>
  <create>
    <domain:create xmlns:domain="urn:ietf:params:xml:ns:domain-1.0">
      <domain:name>example.com</domain:name>
      <domain:registrant>con1</domain:registrant>
      <domain:authInfo><domain:pw>s3cretAuth</domain:pw></domain:authInfo>
    </domain:create>
  </create>
  <extension>
    <secDNS:create xmlns:secDNS="urn:ietf:params:xml:ns:secDNS-1.1">
      <secDNS:maxSigLife>604800</secDNS:maxSigLife>
      <secDNS:dsData>
        <secDNS:keyTag>12345</secDNS:keyTag>
        <secDNS:alg>13</secDNS:alg>
        <secDNS:digestType>2</secDNS:digestType>
        <secDNS:digest>49FD46E6C4B45C55D4AC49FD46E6C4B45C55D4AC49FD46E6C4B45C55D4AC1234</secDNS:digest>
      </secDNS:dsData>
    </secDNS:create>
  </extension>
  <clTRID>dnssec-create-1</clTRID>
</command>
```

Update a domain. `rem` runs before `add`, so one command can replace a record:

```xml
<extension>
  <secDNS:update xmlns:secDNS="urn:ietf:params:xml:ns:secDNS-1.1">
    <secDNS:rem>
      <secDNS:dsData>
        <secDNS:keyTag>12345</secDNS:keyTag><secDNS:alg>13</secDNS:alg>
        <secDNS:digestType>2</secDNS:digestType>
        <secDNS:digest>49FD46E6C4B45C55D4AC49FD46E6C4B45C55D4AC49FD46E6C4B45C55D4AC1234</secDNS:digest>
      </secDNS:dsData>
    </secDNS:rem>
    <secDNS:add>
      <secDNS:dsData>
        <secDNS:keyTag>54321</secDNS:keyTag><secDNS:alg>13</secDNS:alg>
        <secDNS:digestType>2</secDNS:digestType>
        <secDNS:digest>AB49FD46E6C4B45C55D4AC49FD46E6C4B45C55D4AC49FD46E6C4B45C55D4AC12</secDNS:digest>
      </secDNS:dsData>
    </secDNS:add>
    <secDNS:chg><secDNS:maxSigLife>3600</secDNS:maxSigLife></secDNS:chg>
  </secDNS:update>
</extension>
```

`domain:info` returns the records after `resData`:

```xml
<extension>
  <secDNS:infData xmlns:secDNS="urn:ietf:params:xml:ns:secDNS-1.1">
    <secDNS:maxSigLife>3600</secDNS:maxSigLife>
    <secDNS:dsData>
      <secDNS:keyTag>54321</secDNS:keyTag><secDNS:alg>13</secDNS:alg>
      <secDNS:digestType>2</secDNS:digestType>
      <secDNS:digest>AB49FD46E6C4B45C55D4AC49FD46E6C4B45C55D4AC49FD46E6C4B45C55D4AC12</secDNS:digest>
    </secDNS:dsData>
  </secDNS:infData>
</extension>
```

Rules:

| Situation | Result |
|---|---|
| `keyData` anywhere, `urgent="true"` on update | 2102 |
| `secDNS:create` without any `dsData` | 2003 |
| `rem` of a record the domain does not have | 2303 |
| `add` of a record the domain already has (or twice in one command) | 2302 |
| More DS records than `--max-ds-records` (default 8) | 2306 |
| keyTag outside 0-65535, alg or digestType outside 0-255, non-hex digest | 2005 |
| Digest length wrong for the digest type (1: 40, 2: 64, 4: 96 hex characters) | 2306 |
| maxSigLife outside 1-2147483647 | 2005 |
| maxSigLife set while the domain has no DS record | 2306 |
| secDNS-1.0 namespace, in every mode | 2103 |

Other behaviour:

- `rem` runs before `add`. `<secDNS:all>true</secDNS:all>` inside `rem` clears every record. `false` is a no-op.
- When an update leaves the domain without DS records, maxSigLife is cleared too.
- DS changes follow the same gates as any update: a `clientUpdateProhibited` or `pendingDelete` domain gets 2304, and a non-sponsor gets 2201.
- `domain:info` includes `secDNS:infData` only when the domain has DS records. Under `--strict-services` it also needs `secDNS-1.1` to have been declared at login.
- Digests are shown in upper case, whatever case was sent.

## Redemption grace period (RGP, rgp-1.0)

Enable RGP with `--rgp`, `EPP_MOCK_RGP=true` or `epp.WithRGP(true)`. The greeting then also advertises `urn:ietf:params:xml:ns:rgp-1.0`.

| Period | Flag | Default |
|---|---|---|
| redemptionPeriod | `--rgp-redemption` | 720h (30 days) |
| pendingDelete (after redemption) | `--rgp-pending-delete` | 120h (5 days) |
| pendingRestore window (to send the report) | `--rgp-pending-restore` | 168h (7 days) |

All three must be greater than 0 and run on the virtual clock. `--rgp` wins over `--delete-grace`; the server logs a warning at startup if both are set.

Lifecycle:

```text
delete (1001)
  -> pendingDelete + rgpStatus redemptionPeriod
       -> restore request -> pendingRestore
            -> restore report within the window -> restored (domain active again)
            -> window lapses -> back to redemptionPeriod
       -> redemption ends -> rgpStatus pendingDelete
            -> pendingDelete ends -> purged (info 2303, check available)
```

`domain:info` during the lifecycle returns the `pendingDelete` status and the RGP status:

```xml
<extension>
  <rgp:infData xmlns:rgp="urn:ietf:params:xml:ns:rgp-1.0">
    <rgp:rgpStatus s="redemptionPeriod"/>
  </rgp:infData>
</extension>
```

Restore request (the domain must be in redemptionPeriod):

```xml
<command>
  <update>
    <domain:update xmlns:domain="urn:ietf:params:xml:ns:domain-1.0">
      <domain:name>example.com</domain:name>
      <domain:chg/>
    </domain:update>
  </update>
  <extension>
    <rgp:update xmlns:rgp="urn:ietf:params:xml:ns:rgp-1.0">
      <rgp:restore op="request"/>
    </rgp:update>
  </extension>
  <clTRID>rgp-restore-1</clTRID>
</command>
```

The response is 1000 with `rgp:upData` carrying `<rgp:rgpStatus s="pendingRestore"/>`. Then send the report:

```xml
<extension>
  <rgp:update xmlns:rgp="urn:ietf:params:xml:ns:rgp-1.0">
    <rgp:restore op="report">
      <rgp:report>
        <rgp:preData>pre-delete registration data</rgp:preData>
        <rgp:postData>post-restore registration data</rgp:postData>
        <rgp:delTime>2026-01-01T00:00:00Z</rgp:delTime>
        <rgp:resTime>2026-01-02T00:00:00Z</rgp:resTime>
        <rgp:resReason>Registrant error</rgp:resReason>
        <rgp:statement>This registrar has not restored the domain in order to assume the rights to use or sell it.</rgp:statement>
        <rgp:statement>The information in this report is true.</rgp:statement>
      </rgp:report>
    </rgp:restore>
  </rgp:update>
</extension>
```

Result codes:

| Situation | Code |
|---|---|
| RGP is off | 2102 |
| Restore combined with other changes (add, rem, other chg, secDNS update) | 2306 |
| Domain not in the state the operation needs (request needs redemptionPeriod, report needs pendingRestore) | 2304 |
| Not the sponsoring registrar | 2201 |
| Unknown domain | 2303 |
| Report missing a required field, or not exactly two statements | 2003 |
| delTime or resTime not a valid date-time | 2005 |

Mock policies, all deliberate:

- After a lapsed restore the redemption clock continues from the original delete time. It does not restart.
- The report content is not compared with the real domain state. Only the shape and the two dates are checked.
- A restored domain keeps its old exDate, even when that date is already past. There is no bundled renew.
- RGP transitions send no poll messages.
- Transitions run lazily: the next command after the virtual clock passes a deadline applies them.

To move through the lifecycle, advance the clock with the admin `/clock` endpoint or `SimServer.SetClock` / `Advance`.

## Grace periods and expiry (opt-in)

Everything in this section is off by default; with no lifecycle flag the mock behaves exactly as v1.3. Settings: `--grace` (needs `--rgp`), `--add-grace`, `--renew-grace`, `--autorenew-grace`, `--transfer-grace`, `--exdate-mode off|autorenew|expire` and `--transfer-lock`; see [config-reference.md](config-reference.md). All of it runs on the virtual clock and applies to the stateful mode only.

With `--grace`, a create opens an `addPeriod` (default 5d), an explicit renew a `renewPeriod` (5d), an auto-renew an `autoRenewPeriod` (45d) and a completed transfer a `transferPeriod` (5d). A duration of `0` means that default. The window shows in domain info as one `rgp:rgpStatus` element per active window, in the fixed order add, renew, autoRenew, transfer. With one window the output is a single element; with several, `rgpStatus` repeats (assumption A2; an RFC 3915 client must accept repeats). A delete-side status (`redemptionPeriod`, `pendingDelete`) replaces the grace statuses.

### Mock policy: transition table

RFC 3915 leaves the operations allowed in each period and the period lengths to registry policy ("matter of registry operational policy"). The table below is mock policy, not RFC text, and is the behaviour you can rely on or ask to change.

| Active window | delete | explicit renew | transfer request | transfer completes | restore | clock passes End |
|---|---|---|---|---|---|---|
| addPeriod | purged immediately (1000), later info 2303; delete prohibitions and subordinate hosts (2305) still apply first | allowed, opens renewPeriod (coexists) | allowed unless the transfer lock refuses | opens transferPeriod (coexists) | not applicable (not pendingDelete): 2304 | window dropped |
| renewPeriod | normal delete path (RGP redemption when on); exDate is not rolled back; windows cleared | allowed, End extended | allowed | opens transferPeriod | not applicable | dropped |
| autoRenewPeriod | same as renewPeriod | allowed; `curExpDate` must equal the already rolled exDate | allowed | opens transferPeriod | not applicable | dropped |
| transferPeriod | same | allowed | allowed | replaces the window | not applicable | dropped |
| none | v1.3 | v1.3 | v1.3 | opens transferPeriod | v1.3 | - |

### Transfer lock

`--transfer-lock 60d` refuses a transfer request with 2304 and a reason such as `domain is within 60 days of registration/transfer`. The lock runs from the later of crDate and trDate, so a freshly transferred domain is locked again. It lifts the moment the virtual clock passes the anchor plus the lock. Prohibition checks (`clientTransferProhibited` and the like) run first; the lock check follows them.

### Expiry modes

`--exdate-mode autorenew`: when the clock passes exDate the server adds 12 months (stamped with the exDate event time, not the time of the next command), sets `upDate`, opens an `autoRenewPeriod` with `--grace`, and chains if the clock jumped several years. A loop guard stops at 1000 renewals per domain per command and logs once; the next command continues, so a guarded jump differs from small steps. Because exDate changed, a client that renews with the old `curExpDate` gets 2306. That is realistic; re-run `info` first.

`--exdate-mode expire`: the server deletes the domain at exDate: RGP redemption with `--rgp`, `pendingDelete` with `--delete-grace`, otherwise an immediate purge.

- Delete prohibitions (`clientDeleteProhibited`, `serverDeleteProhibited`) are ignored and removed on expiry, and the 2305 subordinate-host check does not apply (registry-initiated).
- Host policy (assumption A3): subordinate hosts of the purged domain that no other domain references are deleted; still-referenced ones lose their addresses (they become external hosts).
- A pending transfer is closed first with `trStatus serverCancelled` (assumption A6).
- A restore in expire mode rolls exDate forward in 12-month steps until it is after the clock, so the restored domain does not expire again at once.
- Server actions leave `upID` unchanged and set `upDate` to the event time (assumption A5).
- Server-initiated deletes are not carried through a seed: a seeded `pendingDelete` domain purges with the normal (client-delete) host policy.

Calling `Advance`/`AdvanceBy`/`SetClock` settles all due events when a lifecycle option is on (assumption A1); with every option off, State after Advance is unchanged. Moving the clock in one jump or in many steps gives the same state and the same poll messages.

Working assumptions A1 to A7 are recorded in [TODO.md](TODO.md) for review. A7: a grace duration of `0` means the ICANN-style default while `--grace` is on; negative values are rejected.

## Seeding

```yaml
domains:
  - name: signed.example
    clID: reg-a
    registrant: con1
    authInfo: s3cretAuth
    maxSigLife: 604800
    dsData:
      - keyTag: 12345
        alg: 13
        digestType: 2
        digest: 49FD46E6C4B45C55D4AC49FD46E6C4B45C55D4AC49FD46E6C4B45C55D4AC1234
  - name: gone.example
    clID: reg-a
    registrant: con1
    authInfo: s3cretAuth
    statuses: [pendingDelete]
    deleteAt: -2d
    rgp:
      status: redemptionPeriod
```

An `rgp` block takes `status` (`redemptionPeriod`, `pendingRestore` or `pendingDelete`), `resTime` (pendingRestore) and `pendingDeleteStart` (pendingDelete). Dates use the seed date grammar. `deleteAt` is the delete time (`delTime`).

Validation:

- An `rgp` block needs `pendingDelete` and `--rgp`.
- Under `--rgp`, a `pendingDelete` domain without an `rgp` block starts in redemptionPeriod.
- The DS cap and the digest-length policy are not enforced on seeds. Syntax is.

`/state` and `SimServer.State()` export the same keys, so an export loads back as a seed. Reset restores DS and RGP state to the seed baseline.

## In-process Go tests

```go
sim := epp.NewSimServer(t,
    epp.WithSeedYAML(seed),
    epp.WithRGP(true),
    epp.WithRGPPeriods(48*time.Hour, 24*time.Hour, 12*time.Hour), // values <= 0 keep the defaults
    epp.WithMaxDSRecords(2),
)
// ... delete over EPP (1001), then:
_, err := sim.Advance(72 * time.Hour) // redemption and pendingDelete elapse
```

The library transfer window default differs from the CLI; see "Library vs CLI transfer window" in [config-reference.md](config-reference.md).

## Go client usage

The Go client (`GenericEPPAdapter` and the internetx, nicat and eurid wrappers) can drive both extensions. They are optional interfaces, so the `registrar.Registrar` interface is unchanged and registrars without the extensions (DENIC/RRI) simply do not implement them.

### Opting in at login

Declare the extension URIs in the registrar config:

```yaml
registrars:
  internetx:
    extensions:
      - urn:ietf:params:xml:ns:secDNS-1.1
      - urn:ietf:params:xml:ns:rgp-1.0
```

A URI is sent in the login `svcExtension` only when it is declared here and the server greeting also advertises it. Without the opt-in, login is byte-identical to earlier releases. Calling a secDNS or RGP operation without the extension negotiated fails fast with `registrar.ErrUnsupported` before any frame is sent.

### DS data (DS only, no keyData)

```go
create := registrar.DomainCreateRequest{
    Name: "example.com", Registrant: "con1", Period: 1,
    SecDNS: &registrar.SecDNSCreate{
        MaxSigLife: 604800,
        DS: []registrar.DSData{{KeyTag: 12345, Alg: 13, DigestType: 1,
            Digest: "49FD46E6C4B45C55D4AC49FD46E6C4B45C55D4AC"}},
    },
}

if m, ok := reg.(registrar.SecDNSManager); ok {
    _, err := m.UpdateSecDNS(ctx, registrar.SecDNSUpdate{
        Name: "example.com",
        Add:  []registrar.DSData{{KeyTag: 54321, Alg: 8, DigestType: 2, Digest: "..."}},
        Rem:  []registrar.DSData{{KeyTag: 12345, Alg: 13, DigestType: 1, Digest: "..."}},
    })
    _ = err
}

info, _ := reg.InfoDomain(ctx, "example.com")
// info.SecDNS (MaxSigLife, DS) and info.RGPStatus ([]string) are filled when the response carries them.
```

`SecDNSUpdate` also has `RemAll`, `MaxSigLife` and `Urgent`. The digest length must match the digest type (40, 64 or 96 hex characters); invalid DS data returns an EPP 2005 error without sending anything.

### RGP restore

```go
if r, ok := reg.(registrar.RGPRestorer); ok {
    _, _ = r.RestoreRequest(ctx, "example.com")
    _, _ = r.RestoreReport(ctx, "example.com", registrar.RestoreReport{
        PreData: "...", PostData: "...",
        DelTime: deleteTime, ResReason: "Registrant error.",
    })
}
```

`PreData`, `PostData`, `DelTime` and `ResReason` must be supplied. `ResTime` defaults to now (UTC) and the two `Statements` default to the RFC 3915 wording.

### YAML scenarios

`create_domain` accepts a `secdns:` block (`max_sig_life`, `ds`). Two new ops:

- `secdns_domain`: `name`, `add`, `rem`, `rem_all`, `max_sig_life`, `urgent`. DS entries use `key_tag`, `alg`, `digest_type`, `digest`. Always quote digests, otherwise YAML reads an all-digit hex string as a number.
- `restore_domain`: `name`, `op` (`request` or `report`) and for reports `pre_data`, `post_data`, `del_time`, `res_time` (RFC 3339), `res_reason`, `statement1`, `statement2`, `other`.

`expect.fields` accepts dotted paths into results, for example `SecDNS.MaxSigLife`, `SecDNS.DS.0.KeyTag` and `RGPStatus.0`. Use `SecDNS: null` to assert that no DS data remains.

A registrar that does not implement the interfaces (DENIC/RRI, or a registrar without the extension) makes the step fail with "does not support this operation". Declare `expect: {unsupported: true}` on the step to tolerate that. `unsupported` cannot be combined with `code`, `codes` or `fields`.

See `scenarios/conformance/secdns_lifecycle.yaml` and `rgp_restore.yaml`; they run against the stateful sim (the second one with `WithRGP(true)`).
