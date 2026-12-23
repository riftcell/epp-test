# How-To: Contacts

This guide explains how to test contact lifecycle operations using the EPP Test Framework. It is anchored to the `contact_lifecycle` conformance scenario (`scenarios/conformance/contact_lifecycle.yaml`), which exercises RFC 5733 §3.2 operations: create, info, update, and delete, including domain association to verify referential integrity.

See [Getting Started](getting-started.md) for setup instructions and [Config Reference](config-reference.md) for credential configuration.

## Registrar Interface Methods

The `Registrar` interface exposes contact operations through `ContactManager`:

| Method | Description |
|--------|-------------|
| `CheckContact(ctx, ids...)` | Reports whether one or more contact IDs are available |
| `InfoContact(ctx, id)` | Returns the full contact object for the given ID |
| `CreateContact(ctx, req)` | Registers a new contact |
| `UpdateContact(ctx, req)` | Modifies an existing contact (email, postal address, etc.) |
| `DeleteContact(ctx, id)` | Removes a contact object |

All methods accept `context.Context` as the first argument.

`ContactCreateRequest` carries: `ID`, `Name`, `Org`, `Email`, `Phone`, `Fax`, `Street`, `City`, `StateProvince`, `PostalCode`, `CountryCode`, `AuthInfo`, and `Extensions` for registrar-specific data.

## Conformance Scenario

The `contact_lifecycle` scenario (`scenarios/conformance/contact_lifecycle.yaml`) runs against `internetx`, `nicat`, and `eurid`. After creating and updating a contact, it associates the contact with a domain as its registrant, then deletes the domain before the contact to satisfy referential integrity:

```yaml
name: contact_lifecycle
rfc: "RFC 5733 §3.2"
matrix: [internetx, nicat, eurid]

steps:
  - name: create_contact
    op: create_contact
    params:
      name: "Test User"
      org: "Test Org"
      email: "test@example.com"
      street: ["1 Test St"]
      city: "Vienna"
      state_province: "W"
      postal_code: "1010"
      country_code: "AT"
      phone: "+43.1234567"
      auth_info: "cAuth1"
    expect:
      code: 1000

  - name: info_contact
    op: info_contact
    params:
      id: "${create_contact.ID}"
    expect:
      code: 1000
      fields:
        Email: "test@example.com"

  - name: update_contact
    op: update_contact
    params:
      id: "${create_contact.ID}"
      email: "new@example.com"
    expect:
      code: 1000

  # Associate the contact with a domain as its registrant (CONF-02: contact-domain association).
  - name: create_domain
    op: create_domain
    params:
      name: contact-assoc.example
      registrant: "${create_contact.ID}"
      period: 1
      auth_info: "domAuth01"
    expect:
      code: 1000

  # Remove the domain before its registrant contact (referential integrity).
  - name: delete_domain
    op: delete_domain
    params:
      name: contact-assoc.example
    expect:
      code: 1000

  - name: delete_contact
    op: delete_contact
    params:
      id: "${create_contact.ID}"
    expect:
      code: 1000
```

### Variable Interpolation

`${create_contact.ID}` references the contact handle assigned by the server after creation. The runner captures the `ContactResult` from the `create_contact` step; subsequent steps can reference any field using `${step_name.FieldName}`.

### Referential Integrity Order

EPP registrars reject `DeleteContact` when the contact is still linked to a domain as registrant or technical/admin contact. The scenario explicitly deletes the domain (`delete_domain`) before the contact (`delete_contact`). The runner's cleanup stack also respects this order — cleanup closures run in reverse creation order.

## What to Assert

**`create_contact`** — Assert `code: 1000`. The runner registers a cleanup to call `DeleteContact` at test end. The server assigns a contact handle (ROID-derived ID); capture it with `${create_contact.ID}`.

**`info_contact`** — Assert `code: 1000` and verify specific fields: `Email`, `Name`, `ID`. The `Email` field assertion (`Email: "test@example.com"`) confirms the stored value matches what was sent at create time.

**`update_contact`** — Assert `code: 1000`. Changing `email` to `"new@example.com"` is a minimal smoke test for the update operation. Follow with an `info_contact` step if you want to assert the updated value was persisted.

**`delete_contact`** — Assert `code: 1000`. Attempting to delete a contact that still has active domain associations returns EPP code `2305` (object association prohibits operation).

## Contact transfer (opt-in)

Contact transfer (RFC 5733) is off by default and `contact:transfer` answers 2101. Start the mock with `--contact-transfer` (`EPP_MOCK_CONTACT_TRANSFER`, eppmock `WithContactTransfer()`, `epp.WithContactTransfer()`) to enable it.

- Operations: `request`, `query`, `approve`, `reject`, `cancel`. A request needs the contact's authInfo from the requesting registrar; a missing authInfo gives 2003 and a wrong one 2202.
- Other codes: 2303 unknown contact, 2106 a transfer to the sponsor itself, 2300 already pending, 2304 prohibited by a status such as `clientTransferProhibited`, 2201 wrong party for approve/reject/cancel, 2301 nothing pending.
- A response carries `contact:trnData` (`name` is the contact ID, plus `trStatus`, `reID`, `reDate`, `acID`, `acDate`). The same element is the body of the poll messages ("Transfer requested.", "Transfer approved." and so on).
- A pending transfer auto-approves once the transfer window passes (`--transfer-window`); `nicat`-style immediate transfer applies to domains only.
- Completion changes `clID`, sets `contact:trDate` (shown in contact info) and resets authInfo. It does not change `upDate` and does not cascade to domains that reference the contact; there is no transfer lock for contacts.
- `host:transfer` always answers 2101, with or without the flag.

## nic.at handles and empty passwords

Under `--profile nicat`, `contact:create` with the id `auto` generates the handle (for example `K7Q2M9-NICAT`), and a blank `contact:pw` is accepted and stored as no authInfo. Other profiles keep `auto` as an ordinary id and answer 2003 for a blank password. See [how-to-nicat-deletion.md](how-to-nicat-deletion.md#prof-19-the-auto-contact-handle) and [PROF-20](how-to-nicat-deletion.md#prof-20-contacts-without-a-password).

## Contact cleanup

**Problem.** Registries delete contacts that no domain references, and the sponsor learns about it from a poll message. Without this, a client never sees its contact disappear. Request EVT-03.

**Switch on.** The messages need the `contact_cleanup` poll class; the cleanup itself can run by hand or on an interval.
- Flag: `--poll-events=contact_cleanup` (or `all`) for the messages; `--contact-cleanup-interval` for the automatic run.
- Env var: `EPP_MOCK_POLL_EVENTS`; `EPP_MOCK_CONTACT_CLEANUP_INTERVAL`.
- Go option: `epp.WithPollEvents(...)`, `epp.WithContactCleanupInterval(...)`; `CleanupContacts` on `SimServer`.
- eppmock option: `eppmock.WithPollEvents(...)`, `eppmock.WithContactCleanupInterval(...)` and `CleanupContacts(ctx, registrar)` on the container and `admin.Client` (image 1.5.0 or newer).
- Profile-file key: `poll_messages.contact_cleanup` with the placeholders `{id}`, `{date}` and `{registrar}` (wording only).

**Lifecycle defaults.** No. `--lifecycle-defaults` neither enables the class nor sets an interval; the interval default is off.

**Request and response.** Run a cleanup by hand with `POST /contacts/cleanup` on the admin listener (body `{"registrar": "reg-a"}`, or empty for every sponsor; answer `{"deleted": {"reg-a": ["CC1"]}}`).

- Protected (never deleted): contacts referenced by a domain, with a delete prohibition status, with a pending contact transfer, or referenced by a pending action (`--pending-actions`).
- The interval is a Go duration counted from the clock start. `none` or `0` is off, which is the default. A cleanup runs when the virtual clock crosses a boundary (a multiple of the interval). If one clock move crosses several boundaries, one cleanup runs, stamped at the latest boundary. Moving the clock back rewinds the boundary count.
- Under `--state-scope registrar` without a registrar in the request the cleanup runs for every registry.

**Poll message.** One `contact_cleanup` poll message goes to the sponsor per deleted contact: `Contact CC1 was removed by registry cleanup.` The `eurid` profile words it differently, see [profiles/eurid.md](profiles/eurid.md#poll-message-wording). It never carries panData, also with `--poll-event-pandata`.

**Source and confidence.** Registry practice for orphan contacts; the mock's rules and text. No ledger rule. Confidence: behaviour documented here, wording guess. Sample: `TestContactCleanup` in `examples/admin/contact_cleanup_test.go`.

## Running the Scenario

```sh
# Unit test (mock server, offline)
go test -tags unit -run TestContactLifecycle ./scenarios/conformance/

# Integration test against NiCAT (requires credentials)
EPP_REGISTRARS_NICAT_PASSWORD=secret \
  go test -tags integration -run TestContactLifecycle/nicat ./scenarios/conformance/
```
