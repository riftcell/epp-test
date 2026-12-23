# internetx registry profile

> **Status:** documentation-based, not OT&E-verified. Modelled on public InterNetX documentation; it is not "compatible with" the real registry.

Select it with `--profile internetx` (or `EPP_MOCK_PROFILE=internetx`, or `WithProfile("internetx")` in Go). It needs `--mode=stateful`.

## What it changes

- The greeting advertises `urn:ietf:params:xml:ns:epp:fee-1.0` and `urn:org:domainrobot:ns:ext-1.0`.
- `domain:check` carrying `fee:check` returns a `fee:chkData` answer (see "Fee check").
- The domainrobot contact extension (`domainrobot:contact`) is accepted on contact create and update; its optional `strict` element must be an `xs:boolean` (`true`, `false`, `1`, `0`), otherwise the answer is 2005.
- A transfer request may carry `domainrobot:domaintransfer` (nameservers, registrant, contacts, nsEntry), applied when the transfer completes, and a reject may carry a `nackReason` from 1 to 6 ([how-to-transfers.md](../how-to-transfers.md)).
- Under `--lifecycle-defaults` inline nameservers (`domain:hostAttr`) are accepted; `--restore-mode=request` selects restore on request ([how-to-dnssec-and-rgp.md](../how-to-dnssec-and-rgp.md#prof-24-restore-on-request)).
- Contact create needs a voice number, `cc` must be two upper-case letters and `email` must look like `local@domain.tld` (see "Contact rules").

## Fee check

Request, inside the `<extension>` of a `domain:check`:

```xml
<fee:check xmlns:fee="urn:ietf:params:xml:ns:epp:fee-1.0">
  <fee:command name="renew"><fee:period unit="y">3</fee:period></fee:command>
</fee:check>
```

Response extension (one `fee:cd` per checked name):

```xml
<fee:chkData xmlns:fee="urn:ietf:params:xml:ns:epp:fee-1.0">
  <fee:currency>EUR</fee:currency>
  <fee:cd avail="1"><fee:objID>example.com</fee:objID>
    <fee:command name="renew" standard="1"><fee:period unit="y">3</fee:period><fee:fee>30.00</fee:fee></fee:command>
  </fee:cd>
</fee:chkData>
```

- Currency is EUR only; another currency gets 2306. Command names are create, renew, transfer, restore, update, delete or custom (2005 otherwise); periods are 1-99 `y` or `m` (months round up to whole years).
- Prices are placeholders (confidence guess): for com, net, org, de, at and eu create, renew and transfer cost 10.00 per year and restore costs 50.00. create, renew and transfer scale with the period; restore does not; update, delete and custom are 0.00.
- Names whose first label starts with `premium-` are returned with `fee:class` premium and 500.00 for create, renew and transfer (`standard="0"`).
- Names under a TLD without price data get `avail="0"` with a reason.
- Exact prices: override with a Phase 14 fixture. A fixture matching the fee namespace answers before the profile:

```yaml
version: 1
fixtures:
  - name: exact-fee
    match:
      command: "domain:check"
      id: "*.example.com"
      extensions: [urn:ietf:params:xml:ns:epp:fee-1.0]
    respond:
      code: 1000
      resData: '<domain:chkData xmlns:domain="urn:ietf:params:xml:ns:domain-1.0">...</domain:chkData>'
```

## Contact rules

InterNetX's ext_domainrobot.xsd marks no contact field mandatory; `strict` is an optional boolean. The voice/cc/email rules below are guesses (confidence `guess` in the ledger, logged once when they first apply):

- Contact create without a voice number: 2003. Update that clears the voice: 2306.
- `cc` not two upper-case letters: 2306.
- `email` not of the form `local@domain.tld`: 2306.

Each reason text starts with the rule id in brackets, for example `[internetx.contact.voice.required]`.

## Sources

Public documents only (documentation-based, not OT&E-verified):

- https://github.com/InterNetX/epp-schema-files (vendored XSDs: ext_domainrobot.xsd, rfc8748_fee_extension.xsd)
- https://www.rfc-editor.org/rfc/rfc8748 (EPP Fees extension)

The per-rule sources are in the evidence ledger below.

## Vendored schemas

The XSDs the profile tests validate against live in `third_party/internetx` (MIT, from InterNetX/epp-schema-files). `PROVENANCE` records the commit and retrieval date with a sha256 per file. The licence and provenance are shipped in the mock-servers Docker image at `/licenses/internetx/`. XSD tests need `xmllint` (package `libxml2-utils`); they skip locally without it and fail when `CI=true`.

## Not modelled

The registrar extension (ext_registrar.xsd), the other domainrobot contact fields, the domainrobot poll message format for transfers (only the `nackReason` text suffix exists), and real prices.

## Fixes in v1.5

What each fix changes on the wire, whether it needs `--lifecycle-defaults`, the evidence rows and where to read more.

| Fix | What changes on the wire | Needs --lifecycle-defaults | Ledger rows | Doc section and sample |
|---|---|---|---|---|
| PROF-23 | the `domainrobot:domaintransfer` payload (nameservers, registrant, contacts) is applied when a transfer completes, and `domainrobot:nackReason` (1 to 6) is validated and recorded on reject | no | `internetx.transfer.domaintransfer`, `internetx.transfer.nackreason` | [PROF-23](../how-to-transfers.md#prof-23-the-domaintransfer-payload), [`examples/admin/nicat_internetx_hostattr_test.go`](../../examples/admin/nicat_internetx_hostattr_test.go) (`TestInternetx_TransferExtensionApplied`) |
| OBJ-09 | inline nameservers (`domain:hostAttr`) are accepted on domain create, update and info instead of answering 2102 (`--host-attr` is the explicit option) | yes | `internetx.hostattr.default` | [OBJ-09](../how-to-domains.md#obj-09-inline-nameservers-hostattr), [`examples/admin/nicat_internetx_hostattr_test.go`](../../examples/admin/nicat_internetx_hostattr_test.go) (`TestHostAttr_CreateInfoUpdate`, `TestHostAttr_LifecycleDefaults`) |
| EVT-10 | transfer poll messages use `domainrobot:foa3Notify` and other messages a `domainrobot:job` extension once the poll format is `profile` (`--poll-format=profile` is the explicit option) | yes | `internetx.pollformat.job`, `internetx.pollformat.default` | [EVT-10](../how-to-polling.md#poll-formats), [`examples/admin/poll_format_test.go`](../../examples/admin/poll_format_test.go) (`TestPollFormat_InternetxTransferFoa3Notify`) |

Options that are off by default and are not fixes: [`--restore-mode=request`](../how-to-dnssec-and-rgp.md#lifecycle-defaults-and-none), [`--host-attr`](../how-to-domains.md#obj-09-inline-nameservers-hostattr) and [`--poll-format`](../how-to-polling.md#poll-formats).

## Evidence ledger

Every rule below is generated from `internal/eppsim/profile/data/internetx/ledger.yaml` by `go generate ./internal/eppsim/profile`. Do not edit the table by hand.

<!-- ledger:begin -->
| Rule | Confidence | Description | Source | Retrieved |
|------|------------|-------------|--------|-----------|
| `internetx.greeting.exturi.fee` | inferred | The greeting advertises the RFC 8748 fee-1.0 namespace from InterNetX's schema set. | [src/main/resources/xsd/rfc8748_fee_extension.xsd targetNamespace](https://github.com/InterNetX/epp-schema-files) | 2026-12-11 |
| `internetx.greeting.exturi.domainrobot` | inferred | The greeting advertises the domainrobot ext-1.0 namespace from InterNetX's schema set. | [src/main/resources/xsd/ext_domainrobot.xsd targetNamespace](https://github.com/InterNetX/epp-schema-files) | 2026-12-11 |
| `internetx.fee.namespace` | documented | Fee check uses RFC 8748 fee-1.0 (urn:ietf:params:xml:ns:epp:fee-1.0) as vendored from InterNetX's schema set. | [src/main/resources/xsd/rfc8748_fee_extension.xsd](https://github.com/InterNetX/epp-schema-files) | 2026-12-11 |
| `internetx.fee.commands` | documented | fee:check needs 1+ command named create\|renew\|transfer\|restore\|update\|delete\|custom with an optional period of 1-99 y\|m. | [rfc8748_fee_extension.xsd commandType / domain:periodType](https://github.com/InterNetX/epp-schema-files) | 2026-12-11 |
| `internetx.fee.currency` | guess | Prices are quoted in EUR only; other currencies get 2306. | [no price data published; currency chosen for a German registrar](https://github.com/InterNetX/epp-schema-files) | 2026-12-11 |
| `internetx.fee.standard` | guess | Standard prices are fixed placeholders per TLD and command from embedded YAML; restore is not multiplied by years and update/delete/custom are 0.00. Exact prices belong in Phase 14 fixtures. | [no price data published](https://github.com/InterNetX/epp-schema-files) | 2026-12-11 |
| `internetx.fee.premium` | guess | Names whose first label starts with premium- are returned with class premium and a 500.00 price. | [3.4 Classes (premium)](https://www.rfc-editor.org/rfc/rfc8748) | 2026-12-11 |
| `internetx.domainrobot.namespace` | documented | The domainrobot ext-1.0 contact extension (root element contact) is accepted on contact create and update. | [src/main/resources/xsd/ext_domainrobot.xsd](https://github.com/InterNetX/epp-schema-files) | 2026-12-11 |
| `internetx.domainrobot.strict` | documented | contact/strict is an optional xs:boolean; other values get 2005. The XSD marks no contact field mandatory. | [ext_domainrobot.xsd contactType/strict](https://github.com/InterNetX/epp-schema-files) | 2026-12-11 |
| `internetx.contact.voice.required` | guess | A contact needs a voice number. Tightening beyond RFC 5733: the InterNetX XSD marks no contact field mandatory. | [ext_domainrobot.xsd (all contactType children minOccurs=0)](https://github.com/InterNetX/epp-schema-files) | 2026-12-11 |
| `internetx.contact.cc.format` | guess | cc must be two upper-case letters (2306). Tightening beyond the XSD. | [ext_domainrobot.xsd (all contactType children minOccurs=0)](https://github.com/InterNetX/epp-schema-files) | 2026-12-11 |
| `internetx.contact.email.format` | guess | email must look like local@domain.tld (2306). Tightening beyond the XSD. | [ext_domainrobot.xsd (all contactType children minOccurs=0)](https://github.com/InterNetX/epp-schema-files) | 2026-12-11 |
| `internetx.lifecycle.add-grace` | guess | Mock addPeriod is 5 days under --lifecycle-defaults (gTLD-style as described by InterNetX); the InterNetX page does not state the add grace length. | [add grace length not published](https://snapshot.internetx.com/domain-renewals-this-is-to-do/) | 2026-12-22 |
| `internetx.lifecycle.renew-grace` | guess | Mock renew grace is 5 days under --lifecycle-defaults (ICANN style); InterNetX publishes no renew grace length. | [renew grace not published](https://snapshot.internetx.com/domain-renewals-this-is-to-do/) | 2026-12-22 |
| `internetx.lifecycle.autorenew-grace` | inferred | Mock autoRenewPeriod is 30 days under --lifecycle-defaults (gTLD-style as described by InterNetX: 30-day Auto-Renew Grace Period). 45 days is the ICANN maximum and the mock's built-in default without --lifecycle-defaults. | [Auto-Renew Grace Period](https://snapshot.internetx.com/domain-renewals-this-is-to-do/) | 2026-12-22 |
| `internetx.lifecycle.transfer-grace` | guess | Mock transferPeriod is 5 days under --lifecycle-defaults (ICANN style). | [RFC 3915 section 2.1](https://www.rfc-editor.org/rfc/rfc3915#section-2.1) | 2026-12-22 |
| `internetx.lifecycle.exdate-mode` | inferred | At exDate the domain auto-renews under --lifecycle-defaults (gTLD-style as described by InterNetX). | [Auto-Renew Grace Period](https://snapshot.internetx.com/domain-renewals-this-is-to-do/) | 2026-12-22 |
| `internetx.lifecycle.transfer-lock` | guess | Mock applies a 60 day lock after create or transfer under --lifecycle-defaults; ICANN inter-registrar policy, TLD-dependent, not found in InterNetX documentation. | [Section II.C.2, 60 days after initial registration or transfer](https://www.icann.org/resources/pages/transfer-policy-2016-06-01-en) | 2026-12-22 |
| `internetx.lifecycle.transfer-window` | guess | Mock auto-approves a pending transfer after 5 days under --lifecycle-defaults (gTLD auto-ack); not found in InterNetX documentation. | [Transfer policy, auto-ack of pending transfers](https://www.icann.org/resources/pages/transfer-policy-2016-06-01-en) | 2026-12-22 |
| `internetx.lifecycle.rgp` | inferred | Mock redemptionPeriod 30 days and pendingDelete 5 days under --lifecycle-defaults (gTLD-style as described by InterNetX; matches RFC 3915 and the ICANN model). | [Redemption Grace Period, Pending Delete Phase](https://snapshot.internetx.com/domain-renewals-this-is-to-do/) | 2026-12-22 |
| `internetx.hostattr.default` | guess | Under --lifecycle-defaults the mock accepts inline nameservers (hostAttr) for InterNetX; no registry source found for which nameserver form InterNetX supports. RFC 5731 section 1.1 says a server should use one nameserver form consistently; the mock deliberately accepts both hostObj and hostAttr (never mixed on one domain) so clients can exercise either. Fix: OBJ-09. | [RFC 5731 domain:ns, no registry source found](https://www.rfc-editor.org/rfc/rfc5731#section-1.1) | 2026-12-22 |
| `internetx.restore.mode` | guess | The built-in restore mode stays report (two-step request then report); which restore mode InterNetX supports is not documented in any source found. RFC 3915 allows both request-only and two-step restore; --restore-mode=request selects the former. | [RFC 3915 restore, no registry source found](https://www.rfc-editor.org/rfc/rfc5731#section-1.1) | 2026-12-22 |
| `internetx.transfer.domaintransfer` | guess | A transfer request may carry domainrobot:domaintransfer (ns, registrant, contact, nsEntry; shape per the vendored XSD domainTransferType). Structure errors get 2001, value syntax errors 2005; referenced objects are not looked up at request time. When the transfer completes (auto-approve, immediate, explicit approve, pending-action approve) ns replaces the nameservers and registrant and contact replace the old ones for the gaining registrar; what InterNetX really does with the payload is not documented, so apply semantics are a guess. Any part that cannot be applied (missing or foreign object, bad nameserver count) is skipped and the transfer still completes. A hostAttr-form ns is skipped when the hostAttr option is off. nsEntry is stored and shown in /state only, with no effect on the domain. Fix: PROF-23. | [ext_domainrobot.xsd domainTransferType (commit eca5525)](https://github.com/InterNetX/epp-schema-files) | 2026-12-22 |
| `internetx.transfer.nackreason` | guess | A transfer reject may carry domainrobot:domain/nackReason, an unsignedShort restricted to 1..6 in the XSD (other values get 2005, absent is fine); the meaning of the six values is not documented. The mock records the value and appends it as ' (nackReason N)' to the default reject poll text. The domainrobot poll message format itself is not modelled here. Fix: PROF-23. | [ext_domainrobot.xsd domainType/nackReason (commit eca5525)](https://github.com/InterNetX/epp-schema-files) | 2026-12-22 |
| `internetx.verification.notify` | inferred | Verification case poll messages carry domainrobot:caseVerificationNotify with the domain name, deletionDate and deactivationDate and a fixed providerName. The shape comes from the XSD; when the registry sends it is not documented. Envelope values are fixed profile data. | [src/main/resources/xsd/ext_domainrobot.xsd caseVerificationNotifyType / verificationType](https://github.com/InterNetX/epp-schema-files) | 2026-12-22 |
| `internetx.poll.verification` | guess | Wording of the verification case open, hold, close and delete poll messages. | [no message text published](https://github.com/InterNetX/epp-schema-files) | 2026-12-22 |
| `internetx.transfer.foa3` | guess | With poll format profile, a transfer request message carries domainrobot:foa3Notify (domain, providerName, transferStart, gainingRegistrar). The XSD defines the element; no source says when InterNetX sends it, so it is attached to transfer-request messages only. | [ext_domainrobot.xsd foa3NotifyType](https://github.com/InterNetX/epp-schema-files) | 2026-12-22 |
| `internetx.pollformat.job` | guess | With poll format profile, other mapped classes keep their RFC resData and gain a domainrobot:job extension with a generated svTRID only; the XSD's jobID, jobType, jobAction, jobObject and the miscData trigger values have no source and are omitted. Fix: EVT-10. | [ext_domainrobot.xsd jobType](https://github.com/InterNetX/epp-schema-files) | 2026-12-22 |
| `internetx.pollformat.default` | guess | --lifecycle-defaults turns the profile poll format on for internetx; no InterNetX source states which messages carry the extension. Fix: EVT-10. | [ext_domainrobot.xsd](https://github.com/InterNetX/epp-schema-files) | 2026-12-22 |
<!-- ledger:end -->

## Lifecycle defaults (--lifecycle-defaults)

With `--lifecycle-defaults` (or `WithLifecycleDefaults()`) the server applies this set. Without it nothing changes. Precedence and `none` are described in [how-to-dnssec-and-rgp.md](../how-to-dnssec-and-rgp.md#lifecycle-defaults-and-none).

| Setting | Value | Ledger rule | Confidence |
|---|---|---|---|
| grace | on | `internetx.lifecycle.add-grace` | guess |
| add grace | 5d | `internetx.lifecycle.add-grace` | guess |
| renew grace | 5d | `internetx.lifecycle.renew-grace` | guess |
| autorenew grace | 30d | `internetx.lifecycle.autorenew-grace` | inferred |
| transfer grace | 5d | `internetx.lifecycle.transfer-grace` | guess |
| exdate mode | autorenew | `internetx.lifecycle.exdate-mode` | inferred |
| transfer lock | 60d | `internetx.lifecycle.transfer-lock` | guess |
| transfer window | 5d | `internetx.lifecycle.transfer-window` | guess |
| RGP | on; redemption 30d, pendingDelete 5d | `internetx.lifecycle.rgp` | inferred |
| host attr | on | `internetx.hostattr.default` | guess |

This set is gTLD-style as described by InterNetX, not InterNetX policy; the renew grace, transfer grace, 60 day lock and transfer window are guesses, and the InterNetX page gives no add grace length.
