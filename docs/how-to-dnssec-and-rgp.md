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
