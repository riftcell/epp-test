# How-To: Polling

This guide explains how to test EPP message queue operations using the EPP Test Framework. It is anchored to the `poll_lifecycle` conformance scenario (`scenarios/conformance/poll_lifecycle.yaml`), which exercises RFC 5730 §2.9.2.3: wait for a notification, read it, assert its content, acknowledge it, and verify the queue is empty.

See [Getting Started](getting-started.md) for setup instructions and [Config Reference](config-reference.md) for credential configuration.

## Registrar Interface Methods

The `Registrar` interface exposes polling through `Poller`:

| Method | Description |
|--------|-------------|
| `PollRead(ctx)` | Retrieves the next pending server message. Returns `EPPError{Code: 1300}` when the queue is empty. |
| `PollAck(ctx, msgID)` | Acknowledges and dequeues the message with the given ID. |

Additionally, the runner provides a higher-level `wait_for_poll` op that wraps `PollRead` in a retry loop with a configurable timeout. This is the recommended way to wait for asynchronous notifications (transfer confirmations, domain expiry notices, etc.).

## Conformance Scenario

The `poll_lifecycle` scenario (`scenarios/conformance/poll_lifecycle.yaml`) runs against `internetx`, `nicat`, and `eurid`:

```yaml
name: poll_lifecycle
rfc: "RFC 5730 §2.9.2.3"
matrix: [internetx, nicat, eurid]

steps:
  # wait_for_poll waits for the next available poll message.
  # Note: match_type is omitted — the EPP adapter does not populate PollMessage.Type
  # from wire responses (Type is only available via DENIC RRI). An empty match_type
  # matches any message, which is the correct behavior for EPP scenarios.
  - name: wait_transfer
    op: wait_for_poll
    params:
      timeout: "5s"
    expect:
      code: 1000

  # Read the next pending message from the queue.
  - name: read
    op: poll
    expect:
      code: 1000

  # Acknowledge the message using the ID captured from the read step.
  - name: ack
    op: poll_ack
    params:
      id: "${read.ID}"
    expect:
      code: 1000

  # Verify the queue is empty after acknowledgement (CONF-04: queue empty check).
  - name: verify_empty
    op: poll
    expect:
      code: 1300
```

### `wait_for_poll` vs. Direct `poll`

`wait_for_poll` retries `PollRead` every 200 ms until a message arrives or `timeout` elapses. Use it when the notification may not be immediately available (e.g., waiting for a transfer approval from a losing registrar). The scenario names this step `wait_transfer` to document its purpose.

After `wait_for_poll` finds and acknowledges the message, the `read` step calls `PollRead` directly to demonstrate the manual read pattern and to capture the message ID for explicit acknowledgement.

### `match_type` — EPP vs. RRI

The `match_type` parameter is omitted in the EPP scenario. `GenericEPPAdapter` does not populate `PollMessage.Type` from EPP XML wire responses — the message type is only available via DENIC RRI (`RRIAdapter` populates it). An empty `match_type` matches any message, which is correct for EPP conformance tests. To filter by message type in RRI tests, set `match_type: "TRANSIT"` or another RRI message type.

### EPP Code 1300

`PollRead` returns `EPPError{Code: 1300}` when the message queue is empty. The `verify_empty` step expects `code: 1300`, which demonstrates how to assert that an operation returns a specific non-error code. From an EPP protocol perspective, 1300 is a success response ("Command completed successfully; no messages") — it is not an error.

## What to Assert

**`wait_for_poll`** — Assert `code: 1000`. The op succeeds when a message arrives within the timeout window. The returned `PollMessage` carries: `ID` (for ack), `Type` (RRI only), `Content` (raw message body).

**`poll` (direct read)** — Assert `code: 1000` when you expect a message to be present. The runner captures the `PollMessage` result; use `${read.ID}` to reference the message ID in a subsequent `poll_ack` step.

**`poll_ack`** — Assert `code: 1000`. After a successful ack, the acknowledged message is removed from the queue and will not be returned by subsequent `PollRead` calls.

**Queue-empty check** — Assert `code: 1300` on a `poll` step after all messages have been acknowledged. This pattern confirms that the test cleaned up all generated messages and left the queue in a known state.

## Running the Scenario

```sh
# Unit test (mock server, offline)
go test -tags unit -run TestPollLifecycle ./scenarios/conformance/

# Integration test (requires credentials and a pending poll message)
EPP_REGISTRARS_INTERNETX_PASSWORD=secret \
  go test -tags integration -run TestPollLifecycle/internetx ./scenarios/conformance/
```

## Poll queue on the stateful mock server

In stateful mode (the default) the mock keeps one FIFO poll queue per registrar. The queue lives in the registry. Under `--state-scope=registrar` or `connection` each registrar only sees its own registry, so transfers between two registrars need `--state-scope=global`.

- `poll req` answers 1301 with `<msgQ count id><qDate/><msg/></msgQ>` and the head message, or 1300 when the queue is empty. It repeats the same head message until you ack it.
- `poll ack` of the head msgID answers 1000 with `<msgQ count="N" id="acked"/>`. The count is 0 when the queue becomes empty.
- Acking any other msgID answers 2303. A missing msgID answers 2003.
- msgIDs are 1, 2, 3 and so on, per registry and shared across registrars, so a single queue can have gaps.
- Transfer messages use these texts: "Transfer requested.", "Transfer approved.", "Transfer auto-approved.", "Transfer rejected." and "Transfer cancelled.". Each carries a `domain:trnData` element in `resData`.
- `--max-queue` limits the queue size. When the queue is full, new messages are dropped and logged. The transfer itself still succeeds.
- `--poll-piggyback` adds `<msgQ count id/>` to every response after login, including error responses, while the queue is non-empty. It is never added to the greeting, login or logout. The count reflects the queue after the command ran.
- Go tests can call `Registry.Enqueue` in-process to place their own messages; messages with a payload go through [`EnqueueMessage`](#enqueue-a-message-with-a-payload).

Example 1301 response for a transfer request:

```xml
<response>
  <result code="1301"><msg>Command completed successfully; ack to dequeue</msg></result>
  <msgQ count="1" id="1">
    <qDate>2026-01-15T10:00:00Z</qDate>
    <msg>Transfer requested.</msg>
  </msgQ>
  <resData>
    <domain:trnData xmlns:domain="urn:ietf:params:xml:ns:domain-1.0">
      <domain:name>example.com</domain:name>
      <domain:trStatus>pending</domain:trStatus>
      <domain:reID>registrar-b</domain:reID>
      <domain:reDate>2026-01-15T10:00:00Z</domain:reDate>
      <domain:acID>registrar-a</domain:acID>
      <domain:acDate>2026-01-15T10:00:15Z</domain:acDate>
      <domain:exDate>2027-01-15T10:00:00Z</domain:exDate>
    </domain:trnData>
  </resData>
</response>
```

## Server-initiated messages (opt-in)

**Problem.** A real registry tells the sponsor about things it did on its own: a domain expired, was purged, was restored, was locked or suspended. A client that handles those poll messages needs the mock to produce them. Request EVT-04.

**Switch on.** Off by default; an empty value adds nothing, so the queue, msgQ count and msgIDs stay as in v1.3. Classes: `purge`, `expiry`, `autorenew`, `restore`, `status`, `registry_lock`, `registry_unlock`, `suspend`, `reinstate`, `contact_cleanup`, or `all`. The last five are described in [Registry lock and suspension](#registry-lock-and-suspension) and [Contact cleanup](#contact-cleanup).
- Flag: `--poll-events=registry_lock,suspend,...` and `--poll-event-pandata`.
- Env var: `EPP_MOCK_POLL_EVENTS` and `EPP_MOCK_POLL_EVENT_PANDATA`.
- Go option: `epp.WithPollEvents(...)` and `epp.WithPollEventPanData()` in pkg/mock/epp.
- eppmock option: `eppmock.WithPollEvents(...)` and `eppmock.WithPollEventPanData()` (image 1.5.0 or newer).
- Profile-file key: n/a for the classes; only the wording is a profile-file setting, see [profile-files.md](profile-files.md#poll-message-templates-poll_messages).

**Lifecycle defaults.** No. `--lifecycle-defaults` does not turn any class on. It only sets the poll format (see [Poll formats](#poll-formats)), so an existing setup that combines `--poll-events` with `--lifecycle-defaults` gets registry-formatted messages for nicat, eurid and internetx.

**Request and response.** Nothing to send: the server queues the message when the event happens, and the client reads it with `poll req` and acks it with `poll ack`. The table lists the classes.

| Class | When | Recipient | Text | Encoding |
|---|---|---|---|---|
| `expiry` | `--exdate-mode expire` at exDate | sponsor | `Domain X expired.` | msg only, qDate = exDate |
| `autorenew` | `--exdate-mode autorenew` at exDate | sponsor | `Domain X auto-renewed until YYYY-MM-DD.` | msg only, qDate = the old exDate |
| `purge` | RGP or delete-grace purge, and immediate purge after expiry | sponsor at delete time | `Domain X purged.` | `domain:panData`, paResult 1 |
| `restore` | restore report accepted, or the pendingRestore window lapsed | sponsor | `Domain X restored.` / `Restore of domain X failed.` | `domain:panData`, paResult 1 or 0 |
| `status` | server status set or cleared through the server API (`SetServerStatus`, admin) | sponsor | `Status S added.` / `Status S removed.` | msg only |

- Messages carry the time of the event, not of the command that discovered it. Jumping the clock three years produces the same queue as three one-year steps.
- With immediate-purge expiry and both classes on, `expiry` is followed by `purge` with the same qDate (assumption A4).
- panData follows RFC 5731: `<domain:name paResult="1">`, `<domain:paTRID>` and `<domain:paDate>`. The server never sees client transaction IDs, so `paTRID` holds only a synthetic `<svTRID>MOCK-EVT-<msgID></svTRID>`, in the EPP namespace as `epp:trIDType` requires.
- Status messages come only from the server API, never from client updates.
- The `--max-queue` cap applies: when full, the newest message is dropped and logged (D-16).
- How a message looks can be switched per profile, see [Poll formats](#poll-formats). Verification case messages are always queued, see [how-to-nicat-deletion.md](how-to-nicat-deletion.md#verification-cases). Contact transfer messages (`contact:trnData`) need `--contact-transfer`; see [how-to-contacts.md](how-to-contacts.md#contact-transfer-opt-in).

**Poll message.** The texts are in the table above. The generic wording is the mock's own; the `eurid` profile words some classes differently, see [profiles/eurid.md](profiles/eurid.md#poll-message-wording).

**Source and confidence.** Ledger: `eurid.poll.suspend` and `eurid.poll.reinstate` (`guess`, only the event class is sourced). Sources: RFC 5730 section 2.9.2.3 for the poll command and RFC 5731 section 3.3 for panData. The class set and the texts are the mock's (`guess`). Samples: `TestRegistryLockAndSuspend` in `examples/admin/registry_lock_suspend_test.go` and `TestPollFormat_GenericDefaultHasNoProfilePayload` in `examples/admin/poll_format_test.go`.

## Poll formats

**Problem.** The generic mock queues registry-neutral messages: a text and, for some classes, an RFC `resData`. Real registries wrap the same event in their own format, and a client that parses it needs a message in that shape. Request EVT-10.

**Switch on.** `generic` is the default and leaves every byte as it was. An invalid value exits 2. The startup log shows the effective value and where it came from.
- Flag: `--poll-format=generic|profile`.
- Env var: `EPP_MOCK_POLL_FORMAT`.
- Go option: `epp.WithPollFormat("profile")` in pkg/mock/epp.
- eppmock option: `eppmock.WithPollFormat("profile")` (image 1.5.0 or newer).
- Profile-file key: `defaults: poll_format` in a [profile file](profile-files.md).

Precedence, highest first: the flag, env var or Go option; the profile file key; the built-in lifecycle set that `--lifecycle-defaults` applies; `generic`.

**Lifecycle defaults.** Yes. `--lifecycle-defaults` sets `profile` for nicat, eurid and internetx (it does nothing for the generic profile), so an existing setup that combines `--poll-events` with `--lifecycle-defaults` gets registry-formatted messages. Pass `--poll-format=generic` to keep the old ones.

**Request and response.** The format changes only how a queued message looks. Which messages are queued is still decided by `--poll-events` (and by the always-queued classes: transfers, pending actions, quarantine purge and verification cases). A class a profile has no format for stays generic, whatever the setting.

```go
sim := eppmock.NewSimServer(t,
	eppmock.WithProfile("eurid"),
	eppmock.WithPollFormat("profile"),
	eppmock.WithPollEvents("suspend"))
// after SuspendDomain, poll req carries poll-1.2:pollData with code 2110
```

**Poll message.** Per profile:

| Profile | Mapped classes | Format | RFC `resData` |
|---|---|---|---|
| nicat | `verification_open`, `verification_delete` | `at-ext-message-1.0` `message` element with `type` (`domain-verification-required`, `domain-deleted`), `desc` and `data/entry` | replaced |
| eurid | `suspend`, `quarantine_purge`, `purge`, `domain_transfer` | `poll-1.2:pollData` with context, objectType, object, objectUnicode, action, code and detail; `suspend` is `LEGAL`, `SUSPENDED`, code `2110` | replaced |
| internetx | `domain_transfer`, `purge`, `quarantine_purge`, `restore`, `pending_action`, `status`, `registry_lock`, `registry_unlock`, `suspend`, `reinstate`, `expiry`, `autorenew` | a transfer request carries `domainrobot:foa3Notify` (see [how-to-transfers.md](how-to-transfers.md#foa3notify-on-transfer-requests)); every other mapped class carries a `domainrobot:job` extension with a generated `svTRID` | kept |

Unmapped classes stay generic: for nicat all classes except the two above; for eurid `expiry`, `autorenew`, `restore`, `status`, `contact_transfer`, `registry_lock`, `registry_unlock`, `reinstate`, `contact_cleanup`, `pending_action` and the verification classes; for internetx `contact_transfer`, `contact_cleanup` and the verification classes (these have their own payload, below). The generic profile has no formats, so the setting changes nothing there.

**Source and confidence.** The `pollData` shape and the suspend sample come from the EURid client source and the `at-ext-message` element from nic.at PHP client comments (`inferred`); every other context, action, code and type value, and the choice of which events get which format, is the mock's (`guess`). The InterNetX `job` extension carries only `svTRID`; the XSD's job id, type and action have no source and are left out (`guess`). The `domainrobot` payloads are validated against the vendored InterNetX XSD. Ledger: `nicat.pollformat.message`, `eurid.pollformat.polldata`, `internetx.pollformat.job` and the three `*.pollformat.default` rows. Samples: `TestPollFormat_NicatCaseMessage`, `TestPollFormat_EuridSuspendPollData` and `TestPollFormat_InternetxTransferFoa3Notify` in `examples/admin/poll_format_test.go`.

## InterNetX case notification

**Problem.** Verification cases (see [how-to-nicat-deletion.md](how-to-nicat-deletion.md#verification-cases)) work under every profile, but under InterNetX each case message also carries a notification extension that a client may parse. Request EVT-08.

**Switch on.** Always on under the internetx profile; it is part of the case message and does not need `--poll-format=profile`.
- Flag: `--profile internetx`.
- Env var: `EPP_MOCK_PROFILE=internetx`.
- Go option: `epp.WithProfile("internetx")` in pkg/mock/epp.
- eppmock option: `eppmock.WithProfile("internetx")`.
- Profile-file key: n/a (built into the internetx profile).

**Lifecycle defaults.** No. `--lifecycle-defaults` does not change this message.

**Request and response.** Open a case with the admin route or `OpenVerificationCase`, then `poll req`. Each of the four case messages carries a `domainrobot:caseVerificationNotify` extension with the domain name, `deletionDate`, `deactivationDate` and `providerName`. The document is validated against the vendored `ext_domainrobot.xsd`.

**Poll message.** The case message text is the mock's own; the extension carries the data. The transfer-request counterpart is [foa3Notify](how-to-transfers.md#foa3notify-on-transfer-requests).

**Source and confidence.** Ledger: `internetx.poll.verification`. Source: the InterNetX XSD (`inferred` for the element, `guess` for when it is sent and for the values). Sample: `TestVerificationCase_InternetxPollCarriesNotify` in `examples/admin/verification_case_test.go`.

## Enqueue a message with a payload

**Problem.** A client that parses `resData` or `extension` content of poll messages needs the mock to queue messages with that content, not only text. Request EVT-09.

**Switch on.** Always available, no flag. It needs the admin listener.
- Flag: `--admin-addr` (for `POST /poll/enqueue`); no dedicated flag.
- Env var: n/a, use the admin listener env of your setup.
- Go option: `SimServer.EnqueueMessage` in pkg/mock/epp (in-process), or `EnqueueMessage` on `admin.Client`.
- eppmock option: n/a, use the admin client (`EnqueueMessage`; image 1.5.0 or newer).
- Profile-file key: n/a. Seed files take the same `ext` field on a message under `messages:`; a seeded `resData` stays trusted as before.

**Lifecycle defaults.** No.

**Request and response.** `POST /poll/enqueue` on the admin listener. All fields are optional except `registrar` and `msg`, and the old body with only those two keys behaves exactly as before.

| Field | Meaning |
|-------|---------|
| `msg` | The `<msg>` text. |
| `resData` | XML placed inside `<resData>`. |
| `ext` | XML placed inside `<extension>`. |
| `panData` | `{name, result, date, clTRID, svTRID}` renders `domain:panData` with `paTRID` children. |
| `transfer` | A `domain:trnData` payload, as in seed files. |
| `qDate` | The queue date; defaults to the clock time. |

`resData` and `ext` are checked before the message is queued: the XML must be well-formed and every namespace prefix must be bound. A bad payload is refused with 400 and the parser message (`invalid message XML: ...`), and nothing is queued.

```go
c := admin.New(sim.AdminURL(), "")
_, err := c.EnqueueMessage(ctx, admin.MessageSpec{
	Registrar: "reg-a",
	Msg:       "registry notice",
	Ext:       `<x:note xmlns:x="urn:example:note">hello</x:note>`,
	ResData:   `<n:data xmlns:n="urn:example:data"><n:v>1</n:v></n:data>`,
})
```

**Poll message.** The next `poll req` for `reg-a` answers 1301 with the text in `<msg>`, the `resData` payload inside `<resData>` and the `ext` payload inside `<extension>`. The text and payloads are yours; the mock does not interpret them.

**Source and confidence.** RFC 5730 section 2.9.2.3 (poll). No ledger rule: documented behaviour of the protocol. Sample: `TestEnqueuePayload` in `examples/admin/enqueue_payload_test.go`.

## Registry lock and suspension

**Problem.** Registries lock and suspend domains on their own, and a client has to cope with the statuses and the poll messages that follow. Requests EVT-01 and EVT-02.

**Switch on.** The messages need `--poll-events` with the classes `registry_lock`, `registry_unlock`, `suspend`, `reinstate` (or `all`). The actions themselves need no flag: they run through the admin routes.
- Flag: `--poll-events=registry_lock,registry_unlock,suspend,reinstate` and `--poll-event-pandata`.
- Env var: `EPP_MOCK_POLL_EVENTS` and `EPP_MOCK_POLL_EVENT_PANDATA`.
- Go option: `epp.WithPollEvents(...)`, `epp.WithPollEventPanData()`; methods `LockDomain`, `UnlockDomain`, `SuspendDomain`, `ReinstateDomain` on `SimServer`.
- eppmock option: `eppmock.WithPollEvents(...)`, `eppmock.WithPollEventPanData()` and the same four methods (image 1.5.0 or newer for these names); they also exist on `admin.Client`.
- Profile-file key: n/a for the switch; the message wording is `poll_messages`, see [profile-files.md](profile-files.md#poll-message-templates-poll_messages).

**Lifecycle defaults.** No. `--lifecycle-defaults` neither turns the classes on nor changes the lock rules. Under the `eurid` and `internetx` profiles it sets the poll format, which changes how the messages look (see [Poll formats](#poll-formats)).

**Request and response.** `POST /domain/lock`, `/domain/unlock`, `/domain/suspend` and `/domain/reinstate` with `{"registrar": "reg-a", "domain": "x.example"}` answer `{registrar, domain, action}`.

- A lock adds `serverDeleteProhibited`, `serverTransferProhibited` and `serverUpdateProhibited`; an unlock removes them. Only statuses the lock added are removed: a status that was already set (by the seed or `/status`) stays when the lock is lifted.
- A suspension adds `serverHold` and a reinstatement removes it, under the same ownership rule: a `serverHold` that was already there stays (`holdPreset`). A suspension only sets `serverHold`; it does not block client commands.
- Refusals answer 409: locking a locked domain (`domain is already registry locked`), unlocking an unlocked one, suspending a suspended one, reinstating one that is not suspended, locking a `pendingDelete` domain. An unknown domain answers 404.
- `ClearServerStatus` and the `/status` clear op refuse a status owned by a lock or suspension and tell you to unlock or reinstate instead.
- Seed and `/state` carry the markers `registryLock`, `registryLockOwned`, `suspended` and `holdPreset` on a domain (all omitted when unset). Seed validation: `registryLock requires serverDeleteProhibited, serverTransferProhibited and serverUpdateProhibited`; each `registryLockOwned` entry must be one of those three.

**Poll message.** Each call queues one poll message to the sponsor when its class is enabled. Default text: `Registry lock applied to domain X.`, `Registry lock lifted from domain X.`, `Domain X suspended by the registry.`, `Domain X reinstated by the registry.` The `eurid` profile has its own wording, see [profiles/eurid.md](profiles/eurid.md#poll-message-wording). `--poll-event-pandata` attaches `domain:panData` with `paResult="1"` to these four classes (off by default). The `contact_cleanup` class never gets panData.

**Source and confidence.** RFC 5731 section 2.3 for the server statuses; the lock and suspend workflow follows registry practice, for example EURid's registry lock. Ledger: `eurid.poll.suspend` and `eurid.poll.reinstate` (`guess`, wording only). Confidence: statuses high, message wording guess. Sample: `TestRegistryLockAndSuspend` in `examples/admin/registry_lock_suspend_test.go`.

## Contact cleanup

Registries remove contacts that no domain uses and tell the sponsor. The mock does this on demand and on a virtual-clock interval, with the `contact_cleanup` poll class; the rules, route and flag are described in [how-to-contacts.md](how-to-contacts.md#contact-cleanup). Sample: `examples/admin/contact_cleanup_test.go`.

## Quarantine purge

With `--quarantine` on, the end of a quarantine period purges the domain and queues one `quarantine_purge` message to its last sponsor. It is always queued and is not gated by `--poll-events`. The template placeholders are `{name}`, `{date}` and `{registrar}`. See [how-to-eurid-deletion.md](how-to-eurid-deletion.md#prof-28-purge-after-quarantine). Sample: `examples/admin/eurid_deletion_test.go`.

## Pending actions (1001)

**Problem.** A registry that decides later answers 1001 and reports the outcome in a `domain:panData` poll message (RFC 5731 section 3.3). Request EVT-11.

**Switch on.** Off by default; an invalid list exits 2. Values: `create`, `renew`, `transfer`, `update`, or `all`.
- Flag: `--pending-actions=create,renew,transfer,update` or `all`.
- Env var: `EPP_MOCK_PENDING_ACTIONS`.
- Go option: `epp.WithPendingActions(...)` in pkg/mock/epp.
- eppmock option: `eppmock.WithPendingActions(...)` (image 1.5.0 or newer).
- Profile-file key: n/a; the wording is the `pending_action` template class under `poll_messages`.

**Lifecycle defaults.** No. `--lifecycle-defaults` does not enable any pending action. Under internetx the poll format `profile` (set by the defaults) gives the pending message a `domainrobot:job` extension.

**Request and response.** Approve or deny with `POST /pending/approve` and `POST /pending/deny` (`{"registrar": "", "domain": "x.example"}`, answer `{registrar, domain, action}`), or `ApprovePending` and `DenyPending` on `admin.Client`, `SimServer` and the eppmock container. Nothing pending answers 404.

- `create`: the domain exists at once with `pendingCreate`; approve opens the add grace, deny removes the domain without a redemption period. The 1001 response carries `domain:creData`.
- `renew` and `update`: the command is stored and applied on approve; a deny drops it. The 1001 response carries no `resData`. An approved update that no longer validates returns the error and stays pending.
- `transfer`: the request runs all normal checks, then waits. Nothing is queued and no transfer record exists until approval; approve then builds the normal record with `reDate` set to the approval time (the requester gets the usual `trnData` message first, then the panData), deny restores the domain. The 1001 response carries the existing `trnData` element.
- Every other transform on a pending domain answers 2304. One pending action per domain. There is no clock auto-resolution.
- `registrar` in the approve and deny calls is the requester; an empty value works with one registry (global scope).
- `/state` lists pending actions under `pending`. Seeding pending actions is not supported in this release: a `pending` key in a seed is accepted and ignored so that an exported state still loads.
- With the option unset, response bytes and svTRID numbering (`mock-N`) are unchanged.

**Poll message.** The requester's poll queue receives `domain:panData` with `paResult` 1 (approved) or 0 (denied) and a `paTRID` holding the `clTRID` of the original command and the `svTRID` of its 1001 response. This message is queued whether or not `--poll-events` is set. Its text is `Pending create for domain X: approved.` and can be reworded with the `pending_action` template class.

**Source and confidence.** RFC 5731 sections 3.2.1 to 3.2.5 and 3.3. No ledger rule. Confidence: protocol flow high; text wording is the mock's. Sample: `TestPendingActions` in `examples/admin/pending_actions_test.go`.

## `advance_clock`

`advance_clock` moves the mock's virtual clock inside a scenario, so time-based lifecycle events (grace windows, expiry, transfer auto-approval) happen without waiting. `params.by` is an offset such as `+30d`, `+1y` or `+36h`.

```yaml
- name: skip the add grace
  op: advance_clock
  params:
    by: +6d
```

The runner passes `by` unchanged to the `Options.Clock` hook; the step fails with a clear message when no hook is set. A scenario may declare a top-level `covers:` list of rule ids it exercises. Complete examples are in `scenarios/lifecycle`, one pack per built-in profile.
