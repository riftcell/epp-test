# nic.at contact handles, scheduled delete and withdraw

The nicat profile models four things the nic.at registry does differently from the generic mock: a generated contact handle, contacts without a password, a delete that waits for the expiration date, and the `withdraw` command. Everything here needs `--profile nicat --mode=stateful`. Runnable samples for every section are in [`examples/admin/nicat_internetx_hostattr_test.go`](../examples/admin/nicat_internetx_hostattr_test.go); run them with `go test -tags unit ./examples/admin -run TestNicat`.

Confidence: every behaviour on this page is `guess` in the [evidence ledger](profiles/nicat.md#evidence-ledger) unless a row says otherwise (`nicat.contact.authinfo.empty` is `inferred`). The wire shapes come from the public nic.at PHP client; the consequences (error codes, what is refused, what wins over what) are the mock's own choices and have not been checked against nic.at OT&E.

## Switches

None. These four are profile fixes: they apply whenever the nicat profile is selected, and other profiles are unchanged (the compat tests pin that). The scheduled-delete and withdraw namespaces (`http://www.nic.at/xsd/at-ext-domain-1.0` and `http://www.nic.at/xsd/at-ext-epp-1.0`) are accepted without being advertised in the greeting, so the greeting bytes did not change. Under `--strict-services` the client must declare them at login, otherwise the command answers 2103.

## PROF-19: the `auto` contact handle

**Problem.** nic.at generates the contact handle. A client that sends `auto` as the contact id used to create a contact literally named `auto`.

**Switch on.** Flag `--profile nicat --mode=stateful`. Env var `EPP_MOCK_PROFILE=nicat` (and `EPP_MOCK_MODE=stateful`). Go option `epp.WithProfile("nicat")` in `pkg/mock/epp`. eppmock option `eppmock.WithProfile("nicat")`. Profile-file key `base: nicat`.

**Lifecycle defaults.** No, `--lifecycle-defaults` is not needed: this is a profile fix and is always on under nicat. Other profiles keep `auto` as an ordinary id.

**Request and response.** Under nicat, `contact:create` with id `auto` (any case) answers 1000 and stores the contact under a generated handle: six upper-case letters or digits plus `-NICAT`. The handle is drawn from the server PRNG, so the same `--rand-seed` (`EPP_MOCK_RAND_SEED`, Go `WithRandSeed`) gives the same handle in the same order. A collision with an existing handle is redrawn. The request body (the sample sends it with a full postal address and email around it):

```xml
<create><contact:create xmlns:contact="urn:ietf:params:xml:ns:contact-1.0"><contact:id>auto</contact:id><contact:postalInfo type="int"><contact:name>Jane Doe</contact:name><contact:addr><contact:city>Vienna</contact:city><contact:cc>AT</contact:cc></contact:addr></contact:postalInfo><contact:email>jane@example.com</contact:email><contact:authInfo><contact:pw>s3cret</contact:pw></contact:authInfo></contact:create></create>
```

The response carries the generated id in `contact:creData` (with `--rand-seed 7` it is `TKHXB8-NICAT`):

```xml
<resData><contact:creData xmlns:contact="urn:ietf:params:xml:ns:contact-1.0"><contact:id>TKHXB8-NICAT</contact:id><contact:crDate>2026-01-01T00:00:00Z</contact:crDate></contact:creData></resData>
```

The handle is only a mock guess: the client library strips and upper-cases a `-NICAT` suffix because the registry appends it, and the exact server format is not documented. A domain create that names `auto` as registrant looks for a contact called `auto` and answers 2303.

**Poll message.** None.

**Source and confidence.** Ledger rule `nicat.contact.auto-handle`, confidence `guess`. Source: atEppContactHandle.php in the nic.at PHP client. Sample: `TestNicat_AutoContactHandle` in `examples/admin/nicat_internetx_hostattr_test.go`.

## PROF-20: contacts without a password

**Problem.** The nic.at client sends an empty `contact:pw` when the user gives no password, and the generic mock answers 2003.

**Switch on.** Flag `--profile nicat --mode=stateful`. Env var `EPP_MOCK_PROFILE=nicat` (and `EPP_MOCK_MODE=stateful`). Go option `epp.WithProfile("nicat")` in `pkg/mock/epp`. eppmock option `eppmock.WithProfile("nicat")`. Profile-file key `base: nicat`.

**Lifecycle defaults.** No, `--lifecycle-defaults` is not needed: this is a profile fix and is always on under nicat. The `contact:transfer` check below also needs `--contact-transfer`.

**Request and response.** Under nicat, an empty or blank `contact:pw` (or no `authInfo` element) is accepted on `contact:create` and `contact:update`. No authInfo is stored and `contact:info` omits the `contact:authInfo` element. A `contact:transfer` on such a contact answers 2202 for any password (needs `--contact-transfer`). The generic, internetx and eurid profiles still answer 2003 for a blank password on create; a seeded contact without authInfo gets a random one there. Under nicat a seeded contact without authInfo stays empty.

| Code | Cause |
|---|---|
| 1000 | Created or updated with a blank password |
| 2202 | `contact:transfer` of a contact with no authInfo |
| 2003 | Same request under another profile |

**Poll message.** None.

**Source and confidence.** Ledger rule `nicat.contact.authinfo.empty`: `inferred` for accepting the blank password, `guess` for the 2202 on transfer. Source: atEppCreateContactRequest.php (the client sends an empty password element). Sample: `TestNicat_EmptyContactAuthInfo` in `examples/admin/nicat_internetx_hostattr_test.go`.

## PROF-21: scheduled delete at the expiration date

**Problem.** `domain:delete` with the nic.at `scheduledate` extension asks for the delete to happen at expiry. The mock used to delete at once and ignore the extension.

**Switch on.** Flag `--profile nicat --mode=stateful`. Env var `EPP_MOCK_PROFILE=nicat` (and `EPP_MOCK_MODE=stateful`). Go option `epp.WithProfile("nicat")` in `pkg/mock/epp`. eppmock option `eppmock.WithProfile("nicat")`. Profile-file key `base: nicat`.

**Lifecycle defaults.** No, `--lifecycle-defaults` is not needed: this is a profile fix and is always on under nicat. Other profiles ignore the extension.

**Request and response.** The request (command body and extension):

```xml
<delete><domain:delete xmlns:domain="urn:ietf:params:xml:ns:domain-1.0"><domain:name>example.com</domain:name></domain:delete></delete><extension><at-ext-domain:delete xmlns:at-ext-domain="http://www.nic.at/xsd/at-ext-domain-1.0"><at-ext-domain:scheduledate>expiration</at-ext-domain:scheduledate></at-ext-domain:delete></extension>
```

- `expiration`: the response is 1000 and the domain stays. `domain:info` shows the status `pendingDelete` and no `ok`. When the virtual clock passes exDate the domain is deleted. This wins over expiry autorenew, so no `autorenew` poll message is queued for it.
- `now`, or a delete with no extension: the domain is deleted at once, as before. `now` also overrides an earlier schedule.
- There is no cancel. `domain:renew` and a transfer request on a scheduled domain answer 2304, a second `expiration` schedule answers 2304.

| Code | Cause |
|---|---|
| 1000 | Scheduled, or deleted at once |
| 2003 | `at-ext-domain:delete` without a `scheduledate` element |
| 2005 | `scheduledate` is neither `now` nor `expiration` |
| 2004 | `expiration` when exDate is not in the future |
| 2304 | Second schedule, renew or transfer of a scheduled domain |
| 2201 | Another registrar's domain |
| 2303 | Unknown domain |

**Poll message.** None.

**Source and confidence.** Ledger rule `nicat.delete.scheduled`, confidence `guess`. Source: atEppDomainDeleteExtension.php, atEppDeleteDomainRequest.php and atEppConstants.php in the nic.at PHP client give the namespace and the two values (MEDIUM); every consequence above is a guess. Sample: `TestNicat_ScheduledDeleteExpiration` in `examples/admin/nicat_internetx_hostattr_test.go`.

## PROF-22: withdraw

**Problem.** nic.at clients send a `withdraw` command, which sits in the extension and has no command element in the core namespace. The mock answered 2001 ("no command element").

**Switch on.** Flag `--profile nicat --mode=stateful`. Env var `EPP_MOCK_PROFILE=nicat` (and `EPP_MOCK_MODE=stateful`). Go option `epp.WithProfile("nicat")` in `pkg/mock/epp`. eppmock option `eppmock.WithProfile("nicat")`. Profile-file key `base: nicat`.

**Lifecycle defaults.** No, `--lifecycle-defaults` is not needed: this is a profile fix and is always on under nicat. Under the generic, eurid and internetx profiles the same frame still answers 2001.

**Request and response.** The request (`zd` is `0` or `1`):

```xml
<epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><extension><command xmlns="http://www.nic.at/xsd/at-ext-epp-1.0"><withdraw><domain:withdraw xmlns:domain="http://www.nic.at/xsd/at-ext-domain-1.0"><domain:name>example.com</domain:name><domain:zd value="1"/></domain:withdraw></withdraw><clTRID>W-1</clTRID></command></extension></epp>
```

The response is 1000 with no `resData`. The domain, and the hosts below it, move from the sponsor to the pseudo-registrar `nic.at`. The old sponsor then gets 2201 on `domain:info` and every other command. Log in as `nic.at` (any password unless strict credentials list it) to see the domain. There is no deletion timer. The `zd` value is stored and exported (`zd` in `/state` and in the seed) and has no other effect; it probably means zone delete. Under `--state-scope registrar` the pseudo-registrar has its own registry, so inspect the domain through the admin `/state` instead of a login.

| Code | Cause |
|---|---|
| 2002 | Not logged in |
| 2003 | Missing `domain:name` or `domain:zd` |
| 2005 | `zd` is not `0` or `1` |
| 2201 | Not the sponsor |
| 2303 | Unknown domain |
| 2304 | Pending transfer, scheduled delete, pendingDelete, RGP or quarantine |
| 2103 | Namespace not declared at login under `--strict-services` |

**Poll message.** None.

**Source and confidence.** Ledger rules `nicat.withdraw.command` and `nicat.withdraw.zd`, confidence `guess`. Source: atEppWithdrawRequest.php in the nic.at PHP client for the wire shape (MEDIUM); the move to `nic.at` follows the OpenSRS .at policy (LOW). Sample: `TestNicat_Withdraw` in `examples/admin/nicat_internetx_hostattr_test.go`.

## Verification cases

**Problem.** A registry can ask for proof of identity for a domain. It deactivates the domain (`serverHold`) if the registrant does not report in time, and deletes it if the case stays open. A client has to cope with the statuses, the poll messages and the deletion that follow. Requests EVT-06 (case lifecycle on the virtual clock) and EVT-07 (nic.at defaults and display).

**Switch on.** Flag n/a. Env var n/a. Go option n/a, use the admin client: `OpenVerificationCase(ctx, registrar, domain, deactivation, deletion)` and `ReportVerificationCase(...)` on `admin.Client` and on `SimServer` in `pkg/mock/epp`. eppmock option n/a, use the same two methods on the eppmock container (image 1.5.0 or newer). Profile-file key n/a (the nic.at deadline defaults come from the profile, see below). A case exists only when you open one, so output is unchanged until then.

**Lifecycle defaults.** No, `--lifecycle-defaults` is not needed for the case itself. It does turn on the `profile` poll format for nicat, which changes how two of the case messages look, see [Poll formats](how-to-polling.md#poll-formats). The profile defaults apply when both deadlines are empty (nicat: 21 and 30 days).

**Request and response.** Open and report cases through the admin API:

- `POST /domain/verification/open` with `{"registrar": "reg-a", "domain": "x.example", "deactivation": "21d", "deletion": "30d"}` answers `{domain, opened, deactivation, deletion}` with RFC 3339 times.
- `POST /domain/verification/report` with `{"registrar": "reg-a", "domain": "x.example"}` closes the case as a success report and answers `{registrar, domain, action}`.
- Deadlines: each is an RFC 3339 time or an offset in `d`, `h` or `min` (months and years are refused with 400). A duration deactivation is counted from the moment the case opens, and a duration deletion is counted after the hold (from the deactivation deadline). Both must be given, or neither. With neither, the nic.at defaults apply: serverHold 21 days after opening and deletion 30 days after the hold (opening plus 51 days). Under the generic, eurid and internetx profiles there are no defaults, so opening a case without deadlines answers 400.

- What happens, all on the virtual clock (a single jump over both deadlines gives the same result as small steps):

1. Opening queues the open message. The domain info and the registrant's contact info show `verification:infData` with `<verification:status s="pending"/>` and `<verification:actionDate>` (the deactivation deadline).
2. At the deactivation deadline the domain gets `serverHold`, the status changes to `serverHold` and the hold message is queued with the deadline as qDate.
3. At the deletion deadline the domain is deleted and the delete message is queued. The delete ignores delete prohibitions and cancels a pending transfer. With `--quarantine` on, the domain enters quarantine, so a later quarantine purge message follows the case delete message.
4. A `verification:update` report with result `success` on a `contact:update` of the domain's registrant closes the case, lifts the `serverHold` the case added and queues the close message. A `failure` report, and a success report on an admin or tech contact, change nothing. Without the extension, call `POST /domain/verification/report`.

Rules:

- At most one open case per domain: a second open answers 409. An unknown domain answers 404, and so does a report without an open case. A domain in pendingDelete, RGP or quarantine cannot get a case (409).
- The case owns the `serverHold` only when it added it. A hold from a suspension or the seed stays when the case closes, and a suspension's hold survives the case. Clearing the case's hold through the server status call is refused.
- A case is dropped, with no message, when the domain enters pendingDelete. A transfer keeps the case with the domain, and the messages go to the current sponsor.
- Seeds and `/state` carry the case as a `case` block on the domain (`opened`, `deactivation`, `deletion`, `held`, `hold_added`).

**Poll message.** The four messages (`verification_open`, `verification_hold`, `verification_close`, `verification_delete`) are always queued to the sponsor, whatever `--poll-events` says. Default text: `Verification case opened for domain X. serverHold at T, deletion at T.`, `Domain X placed on serverHold because the verification case is open. Deletion at T.`, `Verification case for domain X closed.`, `Domain X deleted because the verification case was not closed.` The template classes of the same names accept the placeholders `{domain} {registrar} {opened} {deactivation} {deletion}`, see [profile-files.md](profile-files.md#poll-message-templates-poll_messages).

**Source and confidence.** The 21 and 30 day defaults come from the published nic.at schedule (the 30 days after the hold is a reading of it): `documented`. The `pending` and `serverHold` values with `actionDate` follow the shape of the nic.at verification extension in the PHP client: `inferred`; the position of `actionDate` in the contact info is unverified. The poll wording is the mock's own: `guess`. Ledger rules: `nicat.verification.case.defaults`, `nicat.verification.case.info`, `nicat.verification.case.poll`. Sample: `TestVerificationCase_NicatDefaultsHoldThenDelete` and the other `TestVerificationCase_*` tests in [`examples/admin/verification_case_test.go`](../examples/admin/verification_case_test.go). The InterNetX poll payload is in [how-to-polling.md](how-to-polling.md#internetx-case-notification).

## Related options

- Inline nameservers (`domain:hostAttr`) are on for nicat under `--lifecycle-defaults`: [how-to-domains.md](how-to-domains.md#obj-09-inline-nameservers-hostattr).
- Restore on request, `--restore-mode=request`: [how-to-dnssec-and-rgp.md](how-to-dnssec-and-rgp.md#prof-24-restore-on-request).
