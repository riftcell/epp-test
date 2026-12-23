# eurid registry profile

> **Status:** documentation-based, not OT&E-verified. Modelled on public EURid documentation; it is not "compatible with" the real registry.

> **Lowest confidence of all profiles.** No EURid schema or guide was found; every rule is inferred or guessed.

Select it with `--profile eurid` (or `EPP_MOCK_PROFILE=eurid`, or `WithProfile("eurid")` in Go). It needs `--mode=stateful`.

## What it changes

- The greeting lists the five extension URIs of the eurid adapter (contact-ext-1.3, domain-ext-2.4, nsgroup-1.1, homoglyph-1.0, dnsQuality-2.0) in the adapter's urn:ietf form.
- `contact:create` needs a contact-ext type of registrant, billing, tech or onsite. A missing type answers 2003, any other value 2306.
- A domain transfer authInfo is valid for 40 days after it was set on the virtual clock. An expired code answers 2202. Create, update and a completed transfer restart the 40 days.
- The `http://www.eurid.eu/xml/epp/` forms of contact-ext-1.3 and 1.4, domain-ext-2.4 and 2.6 and authInfo-1.1 are accepted at login and in commands as aliases of the urn:ietf forms (PROF-17). The greeting is unchanged.
- `domain:delete` with a `domain-ext:delete` extension schedules a deletion at `delDate` or cancels a scheduled one; the domain stays active until the date (PROF-25). `domain-ext:infData` shows `deletionDate` while scheduled.
- With quarantine on (`--quarantine`, or `--lifecycle-defaults` which sets 40 days) a delete, a scheduled delete that fires, or an expiry puts the domain into quarantine: `serverHold` and `pendingDelete`, `domain-ext:quarantined`, `availableDate`, invisible to other registrars. The sponsor restores it with `domain:renew`; the end of the period purges it and queues one `quarantine_purge` poll message (PROF-18, PROF-26, PROF-27, PROF-28). See [how-to-eurid-deletion.md](../how-to-eurid-deletion.md).

## Poll message wording

**Problem.** The registry event poll messages need EURid-flavoured default text so clients see realistic `<msg>` content.

**Switch on.** Flag: `--poll-events=...` with `--profile eurid`. Env var: `EPP_MOCK_POLL_EVENTS` and `EPP_MOCK_PROFILE`. Go option: `epp.WithProfile("eurid")` and `epp.WithPollEvents(...)` in pkg/mock/epp. eppmock option: `eppmock.WithProfile("eurid")` and `eppmock.WithPollEvents(...)` (image 1.5.0 or newer). Profile-file key: `poll_messages.<class>` with `base: eurid` to override.

**Lifecycle defaults.** No for the wording: it applies whenever the class is enabled. `--lifecycle-defaults` additionally sets the poll format to `profile` (see the Fixes table, EVT-10).

**Request and response.** The poll `<msg>` text of a queued message. They apply only when the class is enabled; without it nothing is queued. A profile file with `base: eurid` inherits these and can override any of them under `poll_messages`. For the formats see [how-to-polling.md](../how-to-polling.md#poll-formats).

**Poll message.** The default texts:

- `registry_lock`: `Domain {name} was placed under registry lock on {date}.`
- `registry_unlock`: `The registry lock on domain {name} was lifted on {date}.`
- `suspend`: `Domain {name} was suspended on {date}.`
- `reinstate`: `Domain {name} was reinstated on {date}.`
- `contact_cleanup`: `Contact {id} was removed by the registry cleanup on {date}.`

**Source and confidence.** Ledger rules `eurid.poll.registry-lock`, `eurid.poll.registry-unlock`, `eurid.poll.suspend`, `eurid.poll.reinstate` and `eurid.poll.contact-cleanup`, confidence `guess`. Only the event classes follow EURid registry behaviour; the wording is the mock's own and is not EURid's message format. Sample: `TestEuridPollWording` in `examples/admin/eurid_poll_wording_test.go`.

## Namespace conflict

The adapter uses `urn:ietf:params:xml:ns:contact-ext-1.3` and the matching urn:ietf names. `configs/epp-test.example.yaml` uses `http://www.eurid.eu/xml/epp/contact-ext-1.3` and `http://www.eurid.eu/xml/epp/domain-ext-2.4`. Neither was confirmed; see ledger rule `eurid.namespace.form`.

## Sources

The 40-day validity is stated on the EURid website (My .eu page); no EURid schema or registrar guide was found.

## Not modelled

nsgroup objects, registrant eligibility, homoglyph and dnsQuality payloads, contact-ext on update, storing or returning the contact type, and authInfo reset when the registrant changes.

## Fixes in v1.5

What each fix changes on the wire, whether it needs `--lifecycle-defaults`, the evidence rows and where to read more.

| Fix | What changes on the wire | Needs --lifecycle-defaults | Ledger rows | Doc section and sample |
|---|---|---|---|---|
| PROF-17 | the profile accepts the `http://www.eurid.eu/xml/epp/` forms of contact-ext-1.3 and 1.4, domain-ext-2.4 and 2.6 and authInfo-1.1 at login and in commands, also under strict services; the greeting is unchanged | no | `eurid.namespace.form` | [PROF-17](../how-to-eurid-deletion.md#prof-17-alias-extension-namespaces), [`examples/admin/eurid_deletion_test.go`](../../examples/admin/eurid_deletion_test.go) (`TestEuridDeletion_ScheduleThenCancel`) |
| PROF-25 | `domain-ext:delete` schedule and cancel are handled instead of refused or ignored; a second schedule replaces the first | no | `eurid.delete.schedule`, `eurid.delete.cancel` | [PROF-25](../how-to-eurid-deletion.md#prof-25-scheduled-delete-and-cancel), [`examples/admin/eurid_deletion_test.go`](../../examples/admin/eurid_deletion_test.go) (`TestEuridDeletion_ScheduleThenCancel`, `TestEuridDeletion_ScheduleAndCancel`) |
| PROF-18 | after a scheduled delete the domain is quarantined for 40 days and `domain-ext:infData` shows quarantined, availableDate and deletionDate (`--quarantine` is the explicit option) | yes | `eurid.lifecycle.quarantine` | [PROF-18](../how-to-eurid-deletion.md#prof-18-quarantine-state-in-info), [`examples/admin/eurid_deletion_test.go`](../../examples/admin/eurid_deletion_test.go) (`TestEuridDeletion_ScheduleAdvanceQuarantine`) |
| PROF-26 | a plain delete and an expiry move the domain into quarantine instead of removing it (`--quarantine` is the explicit option) | yes | `eurid.lifecycle.quarantine` | [PROF-26](../how-to-eurid-deletion.md#prof-26-quarantine-option), [`examples/admin/eurid_deletion_test.go`](../../examples/admin/eurid_deletion_test.go) (`TestEuridDeletion_PlainDeleteQuarantines`) |
| PROF-27 | a renew by the sponsor restores a quarantined domain | yes | `eurid.renew.restore` | [PROF-27](../how-to-eurid-deletion.md#prof-27-restore-by-renew), [`examples/admin/eurid_deletion_test.go`](../../examples/admin/eurid_deletion_test.go) (`TestEuridDeletion_RestoreByRenew`) |
| PROF-28 | the end of the quarantine purges the domain and queues one `quarantine_purge` poll message | yes | `eurid.poll.quarantine-purge` | [PROF-28](../how-to-eurid-deletion.md#prof-28-purge-after-quarantine), [`examples/admin/eurid_deletion_test.go`](../../examples/admin/eurid_deletion_test.go) (`TestEuridDeletion_AdvanceToPurged`) |
| EVT-10 | poll messages use the registry format (`poll-1.2:pollData`) once the poll format is `profile` (`--poll-format=profile` is the explicit option) | yes | `eurid.pollformat.polldata`, `eurid.pollformat.default` | [EVT-10](../how-to-polling.md#poll-formats), [`examples/admin/poll_format_test.go`](../../examples/admin/poll_format_test.go) (`TestPollFormat_EuridSuspendPollData`) |

Options that are off by default and are not fixes: [`--quarantine`](../how-to-eurid-deletion.md#prof-26-quarantine-option) and [`--poll-format`](../how-to-polling.md#poll-formats).

## Evidence ledger

Every rule below is generated from `internal/eppsim/profile/data/eurid/ledger.yaml` by `go generate ./internal/eppsim/profile`. Do not edit the table by hand.

<!-- ledger:begin -->
| Rule | Confidence | Description | Source | Retrieved |
|------|------------|-------------|--------|-----------|
| `eurid.greeting.exturis` | guess | The greeting lists the five extension URIs the eurid adapter declares (contact-ext-1.3, domain-ext-2.4, nsgroup-1.1, homoglyph-1.0, dnsQuality-2.0); no EURid schema was found to confirm them. | [contactExtNS..dnsQualityNS constants](https://github.com/riftcell/epp-test/blob/main/pkg/registrar/eurid/adapter.go) | 2026-12-11 |
| `eurid.namespace.form` | guess | The production client sends the http://www.eurid.eu/xml/epp/ form of contact-ext-1.4, domain-ext-2.6 and authInfo-1.1, which is likely the real one. The greeting still advertises the urn:ietf:params:xml:ns forms (unchanged); the http forms are accepted as aliases at login and in commands. Never verified against OT&E. Fix: PROF-17. | [registrars.eurid.extensions](https://github.com/riftcell/epp-test/blob/main/configs/epp-test.example.yaml) | 2026-12-11 |
| `eurid.authinfo.ttl` | documented | A domain transfer authorisation code is valid for 40 days or until used (EURid help centre); an expired code answers 2202. | [Transfer your domain names (TAC valid for 40 days or until used)](https://eurid.eu/en/manage-your-eu/welcome-to-my-eu/) | 2026-12-22 |
| `eurid.contact.type` | guess | contact:create needs a contact-ext type of registrant, billing, tech or onsite (missing 2003, other values 2306). The element location and value set come from no reachable EURid source. | [buildContactExt (contact-ext-1.3); EURid documentation not found](https://github.com/riftcell/epp-test/blob/main/pkg/registrar/eurid/adapter.go) | 2026-12-11 |
| `eurid.lifecycle.exdate-mode` | inferred | At exDate the domain expires and is purged under --lifecycle-defaults. | [at expiry behaviour](https://support.opensrs.com/support/solutions/articles/201000063545) | 2026-12-22 |
| `eurid.lifecycle.grace` | inferred | No grace windows published; all stay off under --lifecycle-defaults. | [.eu lifecycle](https://openprovider.help/books/domains/page/eu) | 2026-12-22 |
| `eurid.lifecycle.transfer-lock` | inferred | No transfer lock found; none applied under --lifecycle-defaults. | [.eu transfer](https://openprovider.help/books/domains/page/eu) | 2026-12-22 |
| `eurid.lifecycle.quarantine` | guess | 40 day quarantine, applied under --lifecycle-defaults and by delete or expiry when quarantine is on (--quarantine, WithQuarantine or a profile-file defaults key); no rgp-1.0 mapping. Fix: PROF-18, PROF-26. | [.eu quarantine](https://openprovider.help/books/domains/page/eu) | 2026-12-22 |
| `eurid.poll.registry-lock` | guess | Poll message wording for registry lock events under --poll-events registry_lock: only the event class is sourced from EURid registry-event behaviour; the wording is the mock's own, not EURid's format. | [poll_messages.registry_lock](https://github.com/riftcell/epp-test/blob/main/internal/eppsim/profile/data/eurid/profile.yaml) | 2026-12-22 |
| `eurid.poll.registry-unlock` | guess | Poll message wording for registry unlock events under --poll-events registry_unlock: only the event class is sourced from EURid registry-event behaviour; the wording is the mock's own, not EURid's format. | [poll_messages.registry_unlock](https://github.com/riftcell/epp-test/blob/main/internal/eppsim/profile/data/eurid/profile.yaml) | 2026-12-22 |
| `eurid.poll.suspend` | guess | Poll message wording for suspension events under --poll-events suspend: only the event class is sourced from EURid registry-event behaviour; the wording is the mock's own, not EURid's format. | [poll_messages.suspend](https://github.com/riftcell/epp-test/blob/main/internal/eppsim/profile/data/eurid/profile.yaml) | 2026-12-22 |
| `eurid.poll.reinstate` | guess | Poll message wording for reinstatement events under --poll-events reinstate: only the event class is sourced from EURid registry-event behaviour; the wording is the mock's own, not EURid's format. | [poll_messages.reinstate](https://github.com/riftcell/epp-test/blob/main/internal/eppsim/profile/data/eurid/profile.yaml) | 2026-12-22 |
| `eurid.poll.contact-cleanup` | guess | Poll message wording for contact cleanup events under --poll-events contact_cleanup: only the event class is sourced from EURid registry-event behaviour; the wording is the mock's own, not EURid's format. | [poll_messages.contact_cleanup](https://github.com/riftcell/epp-test/blob/main/internal/eppsim/profile/data/eurid/profile.yaml) | 2026-12-22 |
| `eurid.delete.schedule` | guess | domain-ext:delete with schedule/delDate keeps the domain active and deletes it at that date. delDate must be in the future and no later than exDate (2004); missing 2003, unparseable 2005, schedule with cancel 2001. Accepted formats are YYYY-MM-DD (00:00 UTC) and RFC 3339; a second schedule replaces the first. Input formats, ordering of infData children and the error codes come from no reachable EURid source. Fix: PROF-25. | [Scheduled domain deletion; EURid help page and the MIT nic-at php client sample (public)](https://eurid.eu/en/manage-your-eu/welcome-to-my-eu/) | 2026-12-22 |
| `eurid.delete.cancel` | guess | domain-ext:delete with cancel removes a scheduled delete. Error precedence: 2201 for another registrar, then 2304 when nothing is scheduled or the domain is already in quarantine. Fix: PROF-25. | [Cancelling a scheduled deletion; EURid help page (public)](https://eurid.eu/en/manage-your-eu/welcome-to-my-eu/) | 2026-12-22 |
| `eurid.renew.restore` | guess | A domain renew by the sponsor on a quarantined domain restores it to active. The trigger comes from the client team's production traffic; EURid's client library uses delete with cancel instead. A plain delete into quarantine answers 1000. Fix: PROF-27. | [Quarantine and restore; client team production traffic, EURid client library (public)](https://eurid.eu/en/manage-your-eu/welcome-to-my-eu/) | 2026-12-22 |
| `eurid.poll.quarantine-purge` | guess | Poll message sent to the sponsor when quarantine ends and the name becomes registrable again; the wording is the mock's own, not EURid's format. Fix: PROF-28. | [poll_messages.quarantine_purge](https://github.com/riftcell/epp-test/blob/main/internal/eppsim/profile/data/eurid/profile.yaml) | 2026-12-22 |
| `eurid.hostattr.default` | guess | hostAttr stays off for EURid under --lifecycle-defaults: EURid uses hostObj and nsgroup and no hostAttr evidence was found. This deliberately narrows the OBJ-09 wording for EURid. | [RFC 5731 domain:ns, no registry source found](https://www.rfc-editor.org/rfc/rfc5731#section-1.1) | 2026-12-22 |
| `eurid.pollformat.polldata` | inferred | With poll format profile, mapped classes carry a poll-1.2:pollData element in resData (context, objectType, object, objectUnicode, action, code, detail). The shape and the suspend sample (LEGAL, SUSPENDED, 2110) come from the EURid client source; every other context, action and code value is a guess kept as tunable profile data. Unmapped classes stay generic. Fix: EVT-10. | [poll-1.2 pollData parsing](https://github.com/riftcell/epp-test/blob/main/pkg/registrar/eurid/adapter.go) | 2026-12-22 |
| `eurid.pollformat.default` | guess | --lifecycle-defaults turns the profile poll format on for eurid; no EURid source states which events produce which pollData. Fix: EVT-10. | [poll-1.2 pollData parsing](https://github.com/riftcell/epp-test/blob/main/pkg/registrar/eurid/adapter.go) | 2026-12-22 |
<!-- ledger:end -->

## Lifecycle defaults (--lifecycle-defaults)

With `--lifecycle-defaults` (or `WithLifecycleDefaults()`) the server applies this set. Without it nothing changes. Precedence and `none` are described in [how-to-dnssec-and-rgp.md](../how-to-dnssec-and-rgp.md#lifecycle-defaults-and-none).

| Setting | Value | Ledger rule | Confidence |
|---|---|---|---|
| exdate mode | expire | `eurid.lifecycle.exdate-mode` | inferred |
| transfer lock | none | `eurid.lifecycle.transfer-lock` | inferred |
| authInfo validity | 40d | `eurid.authinfo.ttl` | documented |
| grace windows | none | `eurid.lifecycle.grace` | inferred |

The quarantine of 40 days (`eurid.lifecycle.quarantine`, guess) is part of the set: a delete and an expiry quarantine the domain instead of removing it, and it cannot be combined with an RGP or delete grace. Without the switch, and without `--quarantine`, a delete is immediate and expiry purges at exDate. The 40 day authInfo validity applies with or without the switch.
