# nicat registry profile

> **Status:** documentation-based, not OT&E-verified. Modelled on public NiCAT documentation; it is not "compatible with" the real registry.

Select it with `--profile nicat` (or `EPP_MOCK_PROFILE=nicat`, or `WithProfile("nicat")` in Go). It needs `--mode=stateful`.

## What it changes

- The greeting `svID` is `epp-mock nicat: documentation-based, not OT&E-verified` and it advertises the extURI `http://www.nic.at/xsd/at-ext-verification-1.0`.
- `contact:create` and `contact:update` accept one `verification:report`. A `contact:update` may carry only the report (empty or absent `contact:chg`).
- `contact:info` returns `verification:infData` with the stored report (plus server-set `receivedDate` and `clID`) and a `status` of `verified`, `failed` or `none`.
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
| `nicat.verification.status.mapping` | inferred | The stored report sets the status: success -> verified, failure -> failed, no report -> none. pending/serverHold timers are not modelled. | [XSD infData status (commit 8db7c51974fe21dc42494f0851f12dab783603d2)](https://github.com/nic-at/epp-verification-extension) | 2026-12-11 |
| `nicat.verification.info.contact` | documented | contact:info returns infData with the stored report (receivedDate, clID) and status. | [XSD infData (commit 8db7c51974fe21dc42494f0851f12dab783603d2)](https://github.com/nic-at/epp-verification-extension) | 2026-12-11 |
| `nicat.verification.update.reportonly` | documented | A contact:update may carry only a verification report (README example with an empty contact:chg). | [README v1.1 update example (commit 8db7c51974fe21dc42494f0851f12dab783603d2)](https://github.com/nic-at/epp-verification-extension) | 2026-12-11 |
<!-- ledger:end -->
