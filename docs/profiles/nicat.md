# nicat registry profile

> **Status:** documentation-based, not OT&E-verified. Modelled on public NiCAT documentation; it is not "compatible with" the real registry.

Select it with `--profile nicat` (or `EPP_MOCK_PROFILE=nicat`, or `WithProfile("nicat")` in Go). It needs `--mode=stateful`.

## What it changes

- The greeting `svID` is `epp-mock nicat: documentation-based, not OT&E-verified` and it advertises the extURI `http://www.nic.at/xsd/at-ext-verification-1.0`.
- `contact:create` and `contact:update` accept one `verification:report`. A `contact:update` may carry only the report (empty or absent `contact:chg`).
- `contact:info` returns `verification:infData` with the stored report (plus server-set `receivedDate` and `clID`) and a `status` of `verified`, `failed` or `none`.
- `contact:create` with the id `auto` generates a handle such as `K7Q2M9-NICAT`, and a blank contact password is accepted and stored as no authInfo ([how-to-nicat-deletion.md](../how-to-nicat-deletion.md)).
- `domain:delete` with `at-ext-domain:delete` and `scheduledate` `expiration` keeps the domain until exDate (shown as `pendingDelete`); `now` or no extension deletes at once.
- The `withdraw` command moves a domain and its hosts to the pseudo-registrar `nic.at`.
- Under `--lifecycle-defaults` inline nameservers (`domain:hostAttr`) are accepted; `--restore-mode=request` selects restore on request ([how-to-dnssec-and-rgp.md](../how-to-dnssec-and-rgp.md#prof-24-restore-on-request)).
- Domain transfer with the correct authInfo is immediate: 1000, `serverApproved`, the sponsor changes at once, and both registrars get a "Transfer auto-approved." poll message.

## Errors

| Check | Code | Rule |
|-------|------|------|
| Extension element cannot be decoded | 2001 | `nicat.verification.namespace` |
| No report in create/update | 2003 | `nicat.verification.report.required` |
| More than one report | 2306 | `nicat.verification.report.single` |
| `receivedDate` or `clID` sent by client | 2306 | `nicat.verification.report.serverattrs` |
| `result` is not success or failure | 2005 | `nicat.verification.result.values` |
| `verificationDate` missing | 2003 | `nicat.verification.date.notfuture` |
| `verificationDate` not an XML dateTime | 2005 | `nicat.verification.date.notfuture` |
| `verificationDate` in the future | 2306 | `nicat.verification.date.notfuture` |
| `method`/`agent` not 1-64 or `reference` not 1-512 characters | 2005 | `nicat.verification.token.lengths` |

Every rejection reason starts with its rule id in square brackets. Missing authInfo on transfer answers 2003 (core behaviour); a wrong authInfo answers 2202.

## Defaults and overrides

Immediate transfer is a profile default. An explicit `--transfer-window` (or `EPP_MOCK_TRANSFER_WINDOW`, or `WithTransferWindow`) turns it off and is logged at startup.

## Namespace note

The profile uses the XSD targetNamespace `http://www.nic.at/xsd/at-ext-verification-1.0`. The earlier `urn:ietf:params:xml:ns:at-ext-verification-1.0` form and the README's `verificationReport` variant are not accepted: the urn form is not offered at login (2307 under strict services) and is ignored otherwise.

## Sources

Public documents only (documentation-based, not OT&E-verified):

- https://github.com/nic-at/epp-verification-extension (verification extension README and namespace)
- https://www.nic.at/de/transfer (nic.at transfer behaviour)
- `http://www.nic.at/xsd/at-ext-verification-1.0` (XSD targetNamespace)

The per-rule sources are in the evidence ledger below.

## Not modelled

pending and serverHold timers and `actionDate`, domain:info verification status, and verification on reset or seed (reset restores status `none`). The nic.at XSD has no licence, so it is not vendored; the profile implements its documented facts and cites https://github.com/nic-at/epp-verification-extension.

## Fixes in v1.5

What each fix changes on the wire, whether it needs `--lifecycle-defaults`, the evidence rows and where to read more.

| Fix | What changes on the wire | Needs --lifecycle-defaults | Ledger rows | Doc section and sample |
|---|---|---|---|---|
| PROF-19 | `contact:create` with id `auto` answers a generated handle such as `K7Q2M9-NICAT` instead of creating a contact named `auto` | no | `nicat.contact.auto-handle` | [PROF-19](../how-to-nicat-deletion.md#prof-19-the-auto-contact-handle), [`examples/admin/nicat_internetx_hostattr_test.go`](../../examples/admin/nicat_internetx_hostattr_test.go) (`TestNicat_AutoContactHandle`) |
| PROF-20 | an empty contact password is accepted on create and update and no authInfo is stored; a contact transfer on such a contact answers 2202 | no | `nicat.contact.authinfo.empty` | [PROF-20](../how-to-nicat-deletion.md#prof-20-contacts-without-a-password), [`examples/admin/nicat_internetx_hostattr_test.go`](../../examples/admin/nicat_internetx_hostattr_test.go) (`TestNicat_EmptyContactAuthInfo`) |
| PROF-21 | `at-ext-domain:delete` with `scheduledate` `expiration` keeps the domain until exDate and deletes it then, instead of at once | no | `nicat.delete.scheduled` | [PROF-21](../how-to-nicat-deletion.md#prof-21-scheduled-delete-at-the-expiration-date), [`examples/admin/nicat_internetx_hostattr_test.go`](../../examples/admin/nicat_internetx_hostattr_test.go) (`TestNicat_ScheduledDeleteExpiration`) |
| PROF-22 | the `withdraw` command moves the domain and its hosts to the pseudo-registrar `nic.at` instead of answering 2001 | no | `nicat.withdraw.command`, `nicat.withdraw.zd` | [PROF-22](../how-to-nicat-deletion.md#prof-22-withdraw), [`examples/admin/nicat_internetx_hostattr_test.go`](../../examples/admin/nicat_internetx_hostattr_test.go) (`TestNicat_Withdraw`) |
| OBJ-09 | inline nameservers (`domain:hostAttr`) are accepted on domain create, update and info instead of answering 2102 (`--host-attr` is the explicit option) | yes | `nicat.hostattr.default` | [OBJ-09](../how-to-domains.md#obj-09-inline-nameservers-hostattr), [`examples/admin/nicat_internetx_hostattr_test.go`](../../examples/admin/nicat_internetx_hostattr_test.go) (`TestHostAttr_CreateInfoUpdate`, `TestHostAttr_LifecycleDefaults`) |
| EVT-10 | poll messages use the registry format (`at-ext-message`) once the poll format is `profile` (`--poll-format=profile` is the explicit option) | yes | `nicat.pollformat.message`, `nicat.pollformat.default` | [EVT-10](../how-to-polling.md#poll-formats), [`examples/admin/poll_format_test.go`](../../examples/admin/poll_format_test.go) (`TestPollFormat_NicatCaseMessage`) |

Options that are off by default and are not fixes: [`--restore-mode=request`](../how-to-dnssec-and-rgp.md#lifecycle-defaults-and-none), [`--host-attr`](../how-to-domains.md#obj-09-inline-nameservers-hostattr) and [`--poll-format`](../how-to-polling.md#poll-formats).

## Evidence ledger

Every rule below is generated from `internal/eppsim/profile/data/nicat/ledger.yaml` by `go generate ./internal/eppsim/profile`. Do not edit the table by hand.

<!-- ledger:begin -->
| Rule | Confidence | Description | Source | Retrieved |
|------|------------|-------------|--------|-----------|
| `nicat.greeting.exturi` | inferred | The greeting advertises the at-ext-verification-1.0 XSD targetNamespace as an extURI; whether nic.at advertises exactly this string is unverified. | [at-ext-verification-1.0.xsd targetNamespace (commit 8db7c51974fe21dc42494f0851f12dab783603d2)](https://github.com/nic-at/epp-verification-extension) | 2026-12-11 |
| `nicat.transfer.immediate` | inferred | A domain transfer request with the correct authInfo completes immediately (1000, trStatus serverApproved); the nic.at EPP guide was not located. | [authInfo-based transfer](https://www.nic.at/de/transfer) | 2026-12-11 |
| `nicat.verification.namespace` | documented | Extension namespace is the XSD targetNamespace http://www.nic.at/xsd/at-ext-verification-1.0 (CONTEXT D-13's urn:ietf form superseded; the README's verificationReport variant is an upstream typo). | [at-ext-verification-1.0.xsd targetNamespace (commit 8db7c51974fe21dc42494f0851f12dab783603d2)](https://github.com/nic-at/epp-verification-extension) | 2026-12-11 |
| `nicat.verification.report.required` | documented | create and update contain exactly one required report (createUpdateType). | [XSD createUpdateType (commit 8db7c51974fe21dc42494f0851f12dab783603d2)](https://github.com/nic-at/epp-verification-extension) | 2026-12-11 |
| `nicat.verification.report.single` | documented | At most one report per command; more is rejected with 2306. | [XSD createUpdateType (commit 8db7c51974fe21dc42494f0851f12dab783603d2)](https://github.com/nic-at/epp-verification-extension) | 2026-12-11 |
| `nicat.verification.report.serverattrs` | documented | receivedDate and clID on report are server-set; a client sending them gets a policy error (2306). | [README v1.1 report attributes (commit 8db7c51974fe21dc42494f0851f12dab783603d2)](https://github.com/nic-at/epp-verification-extension) | 2026-12-11 |
| `nicat.verification.result.values` | documented | report/result is success or failure. | [XSD report/result (commit 8db7c51974fe21dc42494f0851f12dab783603d2)](https://github.com/nic-at/epp-verification-extension) | 2026-12-11 |
| `nicat.verification.date.notfuture` | documented | verificationDate is an xs:dateTime and must not be in the future. | [README v1.1 verificationDate (commit 8db7c51974fe21dc42494f0851f12dab783603d2)](https://github.com/nic-at/epp-verification-extension) | 2026-12-11 |
| `nicat.verification.token.lengths` | documented | method and agent are tokens of 1-64 characters, reference 1-512. | [XSD report method, reference, agent (commit 8db7c51974fe21dc42494f0851f12dab783603d2)](https://github.com/nic-at/epp-verification-extension) | 2026-12-11 |
| `nicat.verification.status.mapping` | inferred | The stored report sets the status: success -> verified, failure -> failed, no report -> none. A case status (pending or serverHold) of an open verification case on a domain of the registrant overrides the report result. | [XSD infData status (commit 8db7c51974fe21dc42494f0851f12dab783603d2)](https://github.com/nic-at/epp-verification-extension) | 2026-12-11 |
| `nicat.verification.case.defaults` | documented | A verification case puts the domain on serverHold 21 days after opening and deletes it 30 days after the hold (opening plus 51 days). The 30 days after the hold is a reading of the published schedule. | [README v1.1 and the nic.at NIS 2 verification page](https://github.com/nic-at/epp-verification-extension) | 2026-12-22 |
| `nicat.verification.case.info` | inferred | While a case is open, domain info and the registrant's contact info show verification status pending (before the hold) or serverHold, with actionDate. The actionDate position inside the contact infData is unverified. | [README v1.1 domain info example](https://github.com/nic-at/epp-verification-extension) | 2026-12-22 |
| `nicat.verification.case.poll` | guess | Wording of the case open, hold, close and delete poll messages. | [no message text published](https://github.com/nic-at/epp-verification-extension) | 2026-12-22 |
| `nicat.verification.info.contact` | documented | contact:info returns infData with the stored report (receivedDate, clID) and status. | [XSD infData (commit 8db7c51974fe21dc42494f0851f12dab783603d2)](https://github.com/nic-at/epp-verification-extension) | 2026-12-11 |
| `nicat.verification.update.reportonly` | documented | A contact:update may carry only a verification report (README example with an empty contact:chg). | [README v1.1 update example (commit 8db7c51974fe21dc42494f0851f12dab783603d2)](https://github.com/nic-at/epp-verification-extension) | 2026-12-11 |
| `nicat.lifecycle.exdate-mode` | inferred | At exDate the domain auto-renews under --lifecycle-defaults. | [at expiry behaviour](https://support.opensrs.com/support/solutions/articles/201000063448) | 2026-12-22 |
| `nicat.authinfo.ttl` | documented | The domain transfer code is valid for 21 days and bound to one registrar; an expired code answers 2202 under --lifecycle-defaults only. | [confirmation token valid for 21 days](https://www.nic.at/en/how-at-works/faqs/domain-holder) | 2026-12-22 |
| `nicat.lifecycle.grace` | inferred | No add, renew, autorenew or transfer grace published; all windows stay off under --lifecycle-defaults. | [grace periods](https://kb.centralnicreseller.com/domains/tlds/at/) | 2026-12-22 |
| `nicat.lifecycle.transfer-lock` | inferred | No transfer lock published; none applied under --lifecycle-defaults. | [transfers](https://kb.centralnicreseller.com/domains/tlds/at/) | 2026-12-22 |
| `nicat.lifecycle.redemption` | inferred | About 56 days (sources give 55, 56 and 59); not part of the lifecycle defaults; the scheduled delete (nicat.delete.scheduled) is applied, restore on request stays a mode of its own. | [redemption](https://kb.centralnicreseller.com/domains/tlds/at/) | 2026-12-22 |
| `nicat.contact.auto-handle` | guess | A contact:create with id auto (any case) answers 1000 with a generated handle of 6 characters plus -NICAT; the client library strips and upper-cases a -NICAT suffix because the registry appends it, but the exact server-generated format is a guess. Fix: PROF-19. | [atEppContactHandle.php parseContactHandle (commit 9beff6c3eee95e3544c3e8066250f1c27138611d)](https://github.com/nic-at/php-epp-client) | 2026-12-22 |
| `nicat.contact.authinfo.empty` | inferred | A blank contact pw is accepted on create and update and no authInfo is stored or rendered; the client sends an empty pw element when the user gives none. A contact transfer on such a contact answers 2202 (mock policy, guess). Fix: PROF-20. | [atEppCreateContactRequest.php setPassword (commit 9beff6c3eee95e3544c3e8066250f1c27138611d)](https://github.com/nic-at/php-epp-client) | 2026-12-22 |
| `nicat.delete.scheduled` | guess | domain:delete with at-ext-domain:delete/scheduledate=expiration keeps the domain until exDate (info shows pendingDelete, renew and transfer answer 2304, a second schedule 2304, no cancel) and deletes it then, winning over expiry autorenew; scheduledate=now or no extension deletes at once and overrides a schedule; other values 2005, a missing scheduledate element 2003, an exDate not in the future 2004. The namespace and the now and expiration values come from the client library (MEDIUM); every consequence listed here is a guess. Fix: PROF-21. | [atEppDomainDeleteExtension.php, atEppDeleteDomainRequest.php, atEppConstants.php (commit 9beff6c3eee95e3544c3e8066250f1c27138611d)](https://github.com/nic-at/php-epp-client) | 2026-12-22 |
| `nicat.withdraw.command` | guess | The withdraw command (epp/extension/command in at-ext-epp-1.0 with withdraw/domain:withdraw, domain:name and domain:zd value) moves the domain from the sponsor to the pseudo-registrar clID nic.at: 1000 without resData, subordinate hosts move with it, no deletion timer and no source. Only the sponsor may withdraw (2201, unknown name 2303); a pending transfer, scheduled delete, pendingDelete, RGP or quarantine answers 2304. The old sponsor gets 2201 on domain:info. The pseudo-registrar logs in like any clID (any password unless strict credentials list it); under state scope registrar its state is a separate registry, so inspect through the admin state. Wire shape from the client library (MEDIUM), semantics from the OpenSRS .at policy (LOW). Fix: PROF-22. | [atEppWithdrawRequest.php (commit 9beff6c3eee95e3544c3e8066250f1c27138611d); semantics https://support.opensrs.com/support/solutions/articles/201000063448](https://github.com/nic-at/php-epp-client) | 2026-12-22 |
| `nicat.withdraw.zd` | guess | domain:zd value is 0 or 1 (other values 2005, missing 2003); stored on the domain and exported, no behavioural effect. Probably zone delete. Fix: PROF-22. | [atEppWithdrawRequest.php zoneDelete parameter (commit 9beff6c3eee95e3544c3e8066250f1c27138611d)](https://github.com/nic-at/php-epp-client) | 2026-12-22 |
| `nicat.hostattr.default` | guess | Under --lifecycle-defaults the mock accepts inline nameservers (hostAttr) for nic.at; no registry source found for which nameserver form nic.at supports. RFC 5731 section 1.1 says a server should use one nameserver form consistently; the mock deliberately accepts both hostObj and hostAttr (never mixed on one domain) so clients can exercise either. Fix: OBJ-09. | [RFC 5731 domain:ns, no registry source found](https://www.rfc-editor.org/rfc/rfc5731#section-1.1) | 2026-12-22 |
| `nicat.restore.mode` | guess | The built-in restore mode stays report (two-step request then report); which restore mode nic.at supports is not documented in any source found. RFC 3915 allows both request-only and two-step restore; --restore-mode=request selects the former. | [RFC 3915 restore, no registry source found](https://www.rfc-editor.org/rfc/rfc5731#section-1.1) | 2026-12-22 |
| `nicat.pollformat.message` | inferred | With poll format profile, verification_open and verification_delete poll messages carry an at-ext-message-1.0 message element in resData (type, desc, data/entry name). The element shape comes from response comments in the nic.at PHP client; the type values domain-verification-required (open) and domain-deleted (delete) are a guess. All other classes stay generic. Fix: EVT-10. | [at-ext-message-1.0 message element in poll response examples](https://github.com/nic-at/php-epp-client) | 2026-12-22 |
| `nicat.pollformat.default` | guess | --lifecycle-defaults turns the profile poll format on for nicat; nic.at publishes no statement on which messages carry which format. Fix: EVT-10. | [poll message handling](https://github.com/nic-at/php-epp-client) | 2026-12-22 |
<!-- ledger:end -->

## Lifecycle defaults (--lifecycle-defaults)

With `--lifecycle-defaults` (or `WithLifecycleDefaults()`) the server applies this set. Without it nothing changes. Precedence and `none` are described in [how-to-dnssec-and-rgp.md](../how-to-dnssec-and-rgp.md#lifecycle-defaults-and-none).

| Setting | Value | Ledger rule | Confidence |
|---|---|---|---|
| exdate mode | autorenew | `nicat.lifecycle.exdate-mode` | inferred |
| transfer lock | none | `nicat.lifecycle.transfer-lock` | inferred |
| authInfo validity | 21d | `nicat.authinfo.ttl` | documented |
| grace windows | none | `nicat.lifecycle.grace` | inferred |
| host attr | on | `nicat.hostattr.default` | guess |

Transfers stay immediate; the 21 day code expiry applies only under the switch because it changes a transfer that works today; a delete stays immediate unless the request carries the `scheduledate` extension. Inline nameservers are on under the switch; the restore mode stays `report`.
