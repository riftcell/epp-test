# eurid registry profile

> **Status:** documentation-based, not OT&E-verified. Modelled on public EURid documentation; it is not "compatible with" the real registry.

> **Lowest confidence of all profiles.** No EURid schema or guide was found; every rule is inferred or guessed.

Select it with `--profile eurid` (or `EPP_MOCK_PROFILE=eurid`, or `WithProfile("eurid")` in Go). It needs `--mode=stateful`.

## What it changes

- The greeting lists the five extension URIs of the eurid adapter (contact-ext-1.3, domain-ext-2.4, nsgroup-1.1, homoglyph-1.0, dnsQuality-2.0) in the adapter's urn:ietf form.
- `contact:create` needs a contact-ext type of registrant, billing, tech or onsite. A missing type answers 2003, any other value 2306.
- A domain transfer authInfo is valid for 40 days after it was set on the virtual clock. An expired code answers 2202. Create, update and a completed transfer restart the 40 days.

## Namespace conflict

The adapter uses `urn:ietf:params:xml:ns:contact-ext-1.3` and the matching urn:ietf names. `configs/epp-test.example.yaml` uses `http://www.eurid.eu/xml/epp/contact-ext-1.3` and `http://www.eurid.eu/xml/epp/domain-ext-2.4`. Neither was confirmed; see ledger rule `eurid.namespace.form`.

## Sources

The 40-day validity comes from one secondary source (an Openprovider help page); no EURid guide or schema was found.

## Not modelled

Quarantine after delete, nsgroup objects, registrant eligibility, homoglyph and dnsQuality payloads, contact-ext on update, storing or returning the contact type, and authInfo reset when the registrant changes.

## Evidence ledger

Every rule below is generated from `internal/eppsim/profile/data/eurid/ledger.yaml` by `go generate ./internal/eppsim/profile`. Do not edit the table by hand.

<!-- ledger:begin -->
| Rule | Confidence | Description | Source | Retrieved |
|------|------------|-------------|--------|-----------|
| `eurid.greeting.exturis` | guess | The greeting lists the five extension URIs the eurid adapter declares (contact-ext-1.3, domain-ext-2.4, nsgroup-1.1, homoglyph-1.0, dnsQuality-2.0); no EURid schema was found to confirm them. | [contactExtNS..dnsQualityNS constants](https://github.com/riftcell/epp-test/blob/main/pkg/registrar/eurid/adapter.go) | 2026-12-11 |
| `eurid.namespace.form` | guess | Namespaces use the adapter's urn:ietf:params:xml:ns form; the repo sample config uses http://www.eurid.eu/xml/epp/ for contact-ext-1.3 and domain-ext-2.4. Unresolved conflict. | [registrars.eurid.extensions](https://github.com/riftcell/epp-test/blob/main/configs/epp-test.example.yaml) | 2026-12-11 |
| `eurid.authinfo.ttl` | inferred | A domain transfer code is valid for 40 days after it was set; an expired code answers 2202 (single secondary source). | [.eu transfer code validity](https://openprovider.help/books/domains/page/eu) | 2026-12-11 |
| `eurid.contact.type` | guess | contact:create needs a contact-ext type of registrant, billing, tech or onsite (missing 2003, other values 2306). The element location and value set come from no reachable EURid source. | [buildContactExt (contact-ext-1.3); EURid documentation not found](https://github.com/riftcell/epp-test/blob/main/pkg/registrar/eurid/adapter.go) | 2026-12-11 |
<!-- ledger:end -->
