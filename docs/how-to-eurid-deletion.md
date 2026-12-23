# EURid deletion and quarantine

The eurid profile models how a .eu domain leaves the registry: an optional scheduled delete, a quarantine period in which only the sponsor can see and restore the name, and a final purge. Everything here needs `--profile eurid --mode=stateful`. Runnable samples for every section are in [`examples/admin/eurid_deletion_test.go`](../examples/admin/eurid_deletion_test.go); run them with `go test -tags unit ./examples/admin -run TestEuridDeletion`.

Confidence: every behaviour on this page is `guess` in the [evidence ledger](profiles/eurid.md#evidence-ledger) unless a row says otherwise. The mock is documentation-based and has not been checked against OT&E.

## Switches

| Setting | Where | Notes |
|---|---|---|
| quarantine duration | `--quarantine=<duration\|none>` | Off by default. `none` or `0` is off. |
| | `EPP_MOCK_QUARANTINE` | Same values as the flag. |
| | Go `epp.WithQuarantine(d)` | In-process `pkg/mock/epp`. |
| | eppmock `WithQuarantine(d)` | Container image 1.5.0 or newer. |
| | profile file `defaults: quarantine: 960h` | See [profile-files.md](profile-files.md). |
| | `--lifecycle-defaults` with `--profile eurid` | Sets 40 days (960h). |

Precedence: flag, env var or option beats the profile file, which beats the built-in set, which beats off. The startup log shows the source. PROF-17, PROF-18, PROF-25 and PROF-27 need no switch; they are profile fixes.

Quarantine is not RGP: the domain carries no `rgpStatus`. Quarantine together with an RGP or delete grace is a startup error (exit 2).

## PROF-17: alias extension namespaces

**Problem.** The production client declares `http://www.eurid.eu/xml/epp/domain-ext-2.4` (and 2.6, contact-ext-1.3 and 1.4, authInfo-1.1), but the greeting advertises the `urn:ietf:params:xml:ns:` forms.

**Switch on.** Flag: n/a, selected by `--profile eurid`. Env var: `EPP_MOCK_PROFILE=eurid`. Go option: `epp.WithProfile("eurid")` in pkg/mock/epp. eppmock option: `eppmock.WithProfile("eurid")` (image 1.5.0 or newer). Profile-file key: `base: eurid`.

**Lifecycle defaults.** No. This is a profile fix and does not need `--lifecycle-defaults`.

**Request and response.** The http forms are accepted at login (also with `--strict-services`) and in commands, and responses use the form the session declared. The greeting is unchanged. The unadvertised canonical `urn:ietf:params:xml:ns:authInfo-1.1` is the target of the authInfo-1.1 alias (confidence `guess`).

```xml
<svcExtension>
  <extURI>http://www.eurid.eu/xml/epp/domain-ext-2.4</extURI>
</svcExtension>
```

**Poll message.** None.

**Source and confidence.** Ledger rule `eurid.namespace.form`, confidence `guess`: no EURid schema was found. Sample: `TestEuridDeletion_ScheduleThenCancel` in `examples/admin/eurid_deletion_test.go` (alias login under strict services).

## PROF-25: scheduled delete and cancel

**Problem.** EURid lets a registrar schedule a deletion for a future date and cancel it. The domain stays active until then.

**Switch on.** Flag: n/a, selected by `--profile eurid`. Env var: `EPP_MOCK_PROFILE=eurid`. Go option: `epp.WithProfile("eurid")` in pkg/mock/epp. eppmock option: `eppmock.WithProfile("eurid")` (image 1.5.0 or newer). Profile-file key: `base: eurid`.

**Lifecycle defaults.** No. This is a profile fix and does not need `--lifecycle-defaults`.

**Request and response.** Request:

```xml
<delete><domain:delete xmlns:domain="urn:ietf:params:xml:ns:domain-1.0"><domain:name>example.com</domain:name></domain:delete></delete>
<extension><domain-ext:delete xmlns:domain-ext="urn:ietf:params:xml:ns:domain-ext-2.4">
  <domain-ext:schedule><domain-ext:delDate>2026-02-01</domain-ext:delDate></domain-ext:schedule>
</domain-ext:delete></extension>
```

Cancel with `<domain-ext:cancel/>` instead of `schedule`. While scheduled, `domain:info` returns `domain-ext:infData` with `deletionDate` and the domain status stays active. When the virtual clock passes `delDate` the domain goes into quarantine (with quarantine on) or is purged (off).

Policies (mock behaviour, confidence `guess`): `delDate` accepts `YYYY-MM-DD` (00:00 UTC) or an RFC 3339 dateTime; a second schedule replaces the first; the date must be in the future and no later than exDate.

Error codes:

| Code | Cause |
|---|---|
| 1000 | Scheduled or cancelled |
| 2003 | `schedule` without `delDate`, or an empty `delete` element |
| 2005 | `delDate` cannot be parsed |
| 2004 | `delDate` in the past or after exDate |
| 2001 | `schedule` and `cancel` in the same request |
| 2304 | Cancel with nothing scheduled, or the domain is in quarantine |
| 2201 | Another registrar's domain |
| 2303 | Unknown domain, or a quarantined domain of another registrar |

**Poll message.** None.

**Source and confidence.** Ledger rules `eurid.delete.schedule` and `eurid.delete.cancel`, confidence `guess`. Source: EURid help pages and the public client sample; error codes and input formats come from no reachable source. Samples in `examples/admin/eurid_deletion_test.go`: `TestEuridDeletion_ScheduleThenCancel`, `TestEuridDeletion_CancelNothingScheduled`, `TestEuridDeletion_CancelInQuarantine`, `TestEuridDeletion_CancelOtherRegistrar`, `TestEuridDeletion_ScheduleBadDates`, `TestEuridDeletion_ScheduleAndCancel`.

## PROF-18: quarantine state in info

**Problem.** After a scheduled delete fires, a client needs to see that the name is quarantined and when it becomes available.

**Switch on.** Flag: `--quarantine=<duration|none>` (with `--profile eurid --mode=stateful`). Env var: `EPP_MOCK_QUARANTINE`. Go option: `epp.WithQuarantine(d)` in pkg/mock/epp. eppmock option: `eppmock.WithQuarantine(d)` (image 1.5.0 or newer). Profile-file key: `defaults: quarantine: 960h`.

**Lifecycle defaults.** Yes: `--lifecycle-defaults` with `--profile eurid` sets quarantine to 40 days (960h). Without it quarantine is off unless you set it.

**Request and response.** With quarantine on, `domain:info` by the sponsor returns the statuses `serverHold` and `pendingDelete` and this extension, children in this order:

```xml
<domain-ext:infData xmlns:domain-ext="urn:ietf:params:xml:ns:domain-ext-2.4">
  <domain-ext:quarantined>true</domain-ext:quarantined>
  <domain-ext:availableDate>2026-03-13T00:00:00.000Z</domain-ext:availableDate>
  <domain-ext:deletionDate>2026-02-01T00:00:00.000Z</domain-ext:deletionDate>
</domain-ext:infData>
```

`deletionDate` means: for a scheduled domain, the `delDate`; for a quarantined one, the start of quarantine. `availableDate` is the end of quarantine. A check answers `avail="0"` (reason "In quarantine"); other registrars get 2303 on info and 2304 on a transfer request. Update and a second delete answer 2304.

**Poll message.** None.

**Source and confidence.** Ledger rules `eurid.delete.schedule` and `eurid.lifecycle.quarantine`, confidence `guess`. Sample: `TestEuridDeletion_ScheduleAdvanceQuarantine` in `examples/admin/eurid_deletion_test.go`.

## PROF-26: quarantine option

**Problem.** A plain `domain:delete` and an expiry should move the name into quarantine instead of removing it.

**Switch on.** Flag: `--quarantine=<duration|none>` (with `--profile eurid --mode=stateful`). Env var: `EPP_MOCK_QUARANTINE`. Go option: `epp.WithQuarantine(d)` in pkg/mock/epp. eppmock option: `eppmock.WithQuarantine(d)` (image 1.5.0 or newer). Profile-file key: `defaults: quarantine: 960h`.

**Lifecycle defaults.** Yes: `--lifecycle-defaults` with `--profile eurid` sets quarantine to 40 days (960h). Without it quarantine is off unless you set it.

**Request and response.** With `--quarantine=960h` (or any duration) a delete answers 1000 (not 1001; confidence `guess`) and the domain is quarantined at once. With `--exdate-mode expire` an expiry quarantines it too. Quarantine together with `--rgp` or `--delete-grace` is a startup error with exit 2.

**Poll message.** None.

**Source and confidence.** Ledger rule `eurid.lifecycle.quarantine`, confidence `guess`. Sample: `TestEuridDeletion_PlainDeleteQuarantines` in `examples/admin/eurid_deletion_test.go`.

## PROF-27: restore by renew

**Problem.** A registrar needs a way to get a quarantined name back.

**Switch on.** Flag: `--quarantine=<duration|none>` (with `--profile eurid --mode=stateful`). Env var: `EPP_MOCK_QUARANTINE`. Go option: `epp.WithQuarantine(d)` in pkg/mock/epp. eppmock option: `eppmock.WithQuarantine(d)` (image 1.5.0 or newer). Profile-file key: `defaults: quarantine: 960h`.

**Lifecycle defaults.** Yes: `--lifecycle-defaults` with `--profile eurid` sets quarantine to 40 days (960h). Without it quarantine is off unless you set it.

**Request and response.** The sponsor sends `domain:renew` with the current `curExpDate`. The domain returns to active, the statuses and `infData` are gone, and `renData` carries the new exDate. When exDate is already past, the mock rolls it forward by whole years (guess). Only the sponsor may restore (2201 otherwise); a wrong `curExpDate` answers 2306; a purged or unknown name answers 2303.

Conflict note: the client team's production traffic restores with renew, while EURid's own client library uses delete with cancel. The mock implements renew; cancel on a quarantined domain answers 2304. Confidence `guess`.

**Poll message.** None.

**Source and confidence.** Ledger rule `eurid.renew.restore`, confidence `guess`. Samples in `examples/admin/eurid_deletion_test.go`: `TestEuridDeletion_RestoreByRenew`, `TestEuridDeletion_RenewOtherRegistrar`, `TestEuridDeletion_RenewPurgedOrUnknown`.

## PROF-28: purge after quarantine

**Problem.** Tests need to see the name become registrable again and the registry tell the registrar.

**Switch on.** Flag: `--quarantine=<duration|none>` (with `--profile eurid --mode=stateful`). Env var: `EPP_MOCK_QUARANTINE`. Go option: `epp.WithQuarantine(d)` in pkg/mock/epp. eppmock option: `eppmock.WithQuarantine(d)` (image 1.5.0 or newer). Profile-file key: `defaults: quarantine: 960h`.

**Lifecycle defaults.** Yes: `--lifecycle-defaults` with `--profile eurid` sets quarantine to 40 days (960h). Without it quarantine is off unless you set it.

**Request and response.** When the virtual clock passes the end of quarantine (`AdvanceClock`, `POST /clock/advance`) the domain is purged and one poll message is queued for the last sponsor. This message is always queued and is not gated by `--poll-events`.

**Poll message.** Default text: `Domain {name} was deleted at the end of its quarantine period.` Override it with the `quarantine_purge` template class (placeholders `{name}`, `{date}`, `{registrar}`).

**Source and confidence.** Ledger rule `eurid.poll.quarantine-purge`, confidence `guess`. Sample: `TestEuridDeletion_AdvanceToPurged` in `examples/admin/eurid_deletion_test.go`.

## Policy summary

All of these are mock behaviour with confidence `guess`:

- A plain delete into quarantine answers 1000.
- A restore rolls exDate forward by whole years when it is still past.
- A second schedule replaces the first.
- `delDate` accepts a date or a dateTime.
- `deletionDate` is the `delDate` while scheduled and the quarantine start once quarantined; `availableDate` is the end.
- Quarantine together with an RGP or delete grace is a startup error (exit 2).
- The alias `authInfo-1.1` maps to the unadvertised canonical `urn:ietf:params:xml:ns:authInfo-1.1`.
