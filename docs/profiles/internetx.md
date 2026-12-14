# internetx registry profile

> **Status:** documentation-based, not OT&E-verified. Modelled on public InterNetX documentation; it is not "compatible with" the real registry.

Select it with `--profile internetx` (or `EPP_MOCK_PROFILE=internetx`, or `WithProfile("internetx")` in Go). It needs `--mode=stateful`.

## What it changes

- The greeting advertises `urn:ietf:params:xml:ns:epp:fee-1.0` and `urn:org:domainrobot:ns:ext-1.0`.
- `domain:check` carrying `fee:check` returns a `fee:chkData` answer (see "Fee check").
- The domainrobot contact extension (`domainrobot:contact`) is accepted on contact create and update; its optional `strict` element must be an `xs:boolean` (`true`, `false`, `1`, `0`), otherwise the answer is 2005.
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

The registrar extension (ext_registrar.xsd), the other domainrobot contact fields, and real prices.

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
<!-- ledger:end -->
