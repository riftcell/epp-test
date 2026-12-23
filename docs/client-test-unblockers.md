# Client Test Unblockers

Requests from EPP and RRI client developers that the mock servers now answer. Each row names the request, its requirement ID, the section that explains it and a runnable sample test with the Test function names. The sample tests run offline with `go test -tags unit ./examples/...`. A unit test fails when a row is missing, a link or anchor does not resolve, a named test does not exist, a doc section lacks its labelled fields, or a code block in a section differs from its sample.

## Fault injection

| Request | Requirement | Doc section | Sample test |
|---------|-------------|-------------|-------------|
| Change faults while the server runs, without a restart | FAULT-03 | [Runtime faults via /faults](how-to-fault-injection.md#7-runtime-faults-via-faults) | [`examples/faults/runtime_faults_test.go`](../examples/faults/runtime_faults_test.go) (`TestRuntimeFaultsViaAdmin`) |
| Apply a fault to one login only | FAULT-04 | [Limiting faults to a login](how-to-fault-injection.md#8-limiting-faults-to-a-login) | [`examples/faults/login_scope_test.go`](../examples/faults/login_scope_test.go) (`TestLoginScopedHang`, `TestLoginScopeRefusesPreLoginFaults`) |
| Pass a fault profile as text, with no file | FAULT-05 | [Inline fault YAML](how-to-fault-injection.md#9-inline-fault-yaml) | [`examples/faults/login_scope_test.go`](../examples/faults/login_scope_test.go) (`TestInlineProfileDisconnectAtPostGreeting`, `TestInlineProfileRejectsUnknownKey`) |
| Send frames with an impossible length (huge, zero, short header) | FAULT-06 | [Malformed frames](how-to-fault-injection.md#5-malformed-frames) | [`examples/faults/malformed_frames_test.go`](../examples/faults/malformed_frames_test.go) (`TestMalformedKindsOnWire`) |
| Corrupt the response to one command only | FAULT-07 | [Per-command malformed frames](how-to-fault-injection.md#10-per-command-malformed-frames) | [`examples/faults/malformed_frames_test.go`](../examples/faults/malformed_frames_test.go) (`TestPerOpMalformedFrame`) |
| Random delays that a failing run can replay | FAULT-08 | [Random delay ranges](how-to-fault-injection.md#11-random-delay-ranges-and-rand-seed) | [`examples/faults/random_delay_test.go`](../examples/faults/random_delay_test.go) (`TestSeededRangeIsReproducible`, `TestRangeAppliesToCommands`) |
| Deliver frames in small pieces (EPP and RRI) | FAULT-09 | [Split writes](how-to-fault-injection.md#12-split-writes) | [`examples/faults/split_writes_test.go`](../examples/faults/split_writes_test.go) (`TestSplitWritesGreeting`), [`examples/faults/rri_faults_test.go`](../examples/faults/rri_faults_test.go) (`TestRRISplitWrites`) |
| Truncate a frame and close the connection | FAULT-10 | [Malformed frames](how-to-fault-injection.md#5-malformed-frames) | [`examples/faults/malformed_frames_test.go`](../examples/faults/malformed_frames_test.go) (`TestMalformedKindsOnWire`) |
| The same malformed frames from the RRI server | FAULT-11 | [Malformed frames](how-to-fault-injection.md#5-malformed-frames) | [`examples/faults/rri_faults_test.go`](../examples/faults/rri_faults_test.go) (`TestRRIMalformedKinds`) |

## CI and container usability

| Request | Requirement | Doc section | Sample test |
|---------|-------------|-------------|-------------|
| Use pkg/mock/epp with any Go 1.26 release (go.mod floor 1.26.0) | MOD-06 | [Go version floor](getting-started.md#go-version-floor) | CI job `go-floor` in [`.github/workflows/ci.yml`](../.github/workflows/ci.yml) |
| A container health status that CI can wait for, for EPP and RRI | INFRA-07 | [Container health](how-to-docker-mock.md#container-health) | [`examples/ci/infra_test.go`](../examples/ci/infra_test.go) (`TestHealthcheckNotDelayed`) |
| Seed the registry from an environment variable, with no file | INFRA-08 | [Inline fault and seed settings](how-to-docker-mock.md#inline-fault-and-seed-settings-from-env-alone) | [`examples/ci/infra_test.go`](../examples/ci/infra_test.go) (`TestSeedYAMLInlineOrBase64`) |
| Verify the server certificate instead of skipping verification | INFRA-09 | [Verifying the certificate](how-to-docker-mock.md#verifying-the-certificate) | [`examples/ci/infra_test.go`](../examples/ci/infra_test.go) (`TestVerifiedTLS`) |
| Drive the admin API from Go without hand-written HTTP | MOD-07 | [Admin client](how-to-testcontainers.md#admin-client) | [`examples/ci/infra_test.go`](../examples/ci/infra_test.go) (`TestAdminClient`) |

## Admin and state control

| Request | Requirement | Doc section | Sample test |
|---------|-------------|-------------|-------------|
| Reset one registrar without touching the others | STATE-07 | [Reset one registrar](how-to-seed-and-reset.md#reset-one-registrar) | [`examples/admin/registrar_reset_test.go`](../examples/admin/registrar_reset_test.go) (`TestResetOneRegistrarBesideParallel`) |
| Read session counters (logins, logouts, disconnects) | MOCK-10 | [Session information](observability.md#session-information) | [`examples/admin/sessions_logging_test.go`](../examples/admin/sessions_logging_test.go) (`TestSessionsBeforeAfter`) |
| Route simulator logs to the test log | MOCK-11 | [Routing logs](observability.md#routing-logs) | [`examples/admin/sessions_logging_test.go`](../examples/admin/sessions_logging_test.go) (`TestWithLoggerRoutesToTestLog`, `TestWithLogOutput`) |
| Look up one object in State | MOCK-12 | [Look up one object in State](how-to-seed-and-reset.md#look-up-one-object-in-state) | [`examples/admin/state_lookup_test.go`](../examples/admin/state_lookup_test.go) (`TestStateLookup`) |
| Use the admin API on any configuration and change a password | MOCK-13 | [Change a password at runtime](how-to-seed-and-reset.md#change-a-password-at-runtime) | [`examples/admin/admin_everywhere_test.go`](../examples/admin/admin_everywhere_test.go) (`TestSetPasswordThroughAdmin`, `TestResetRegistrarThroughAdmin`) |
| Settle after a clock move with no dummy command | LIFE-10 | [Settle](how-to-seed-and-reset.md#settle) | [`examples/admin/eager_settle_test.go`](../examples/admin/eager_settle_test.go) (`TestEagerSettleNoDummyCommand`) |

## Poll messages and registry events

| Request | Requirement | Doc section | Sample test |
|---------|-------------|-------------|-------------|
| Queue a poll message with `resData`, `ext` or panData | EVT-09 | [Enqueue a message with a payload](how-to-polling.md#enqueue-a-message-with-a-payload) | [`examples/admin/enqueue_payload_test.go`](../examples/admin/enqueue_payload_test.go) (`TestEnqueuePayload`) |
| Registry lock and unlock of a domain | EVT-01 | [Registry lock and suspension](how-to-polling.md#registry-lock-and-suspension) | [`examples/admin/registry_lock_suspend_test.go`](../examples/admin/registry_lock_suspend_test.go) (`TestRegistryLockAndSuspend`) |
| Registry suspension and reinstatement | EVT-02 | [Registry lock and suspension](how-to-polling.md#registry-lock-and-suspension) | [`examples/admin/registry_lock_suspend_test.go`](../examples/admin/registry_lock_suspend_test.go) (`TestRegistryLockAndSuspend`) |
| Registry cleanup of unused contacts | EVT-03 | [Contact cleanup](how-to-contacts.md#contact-cleanup) | [`examples/admin/contact_cleanup_test.go`](../examples/admin/contact_cleanup_test.go) (`TestContactCleanup`) |
| Poll message classes for registry events | EVT-04 | [Server-initiated messages](how-to-polling.md#server-initiated-messages-opt-in) | [`examples/admin/registry_lock_suspend_test.go`](../examples/admin/registry_lock_suspend_test.go) (`TestRegistryLockAndSuspend`) |
| EURid-style wording for those messages | EVT-05 | [eurid profile](profiles/eurid.md#poll-message-wording) | [`examples/admin/eurid_poll_wording_test.go`](../examples/admin/eurid_poll_wording_test.go) (`TestEuridPollWording`, `TestEuridPollWordingNeedsEvents`) |
| Verification case with serverHold and deletion deadlines on the virtual clock | EVT-06 | [Verification cases](how-to-nicat-deletion.md#verification-cases) | [`examples/admin/verification_case_test.go`](../examples/admin/verification_case_test.go) (`TestVerificationCase_NicatDefaultsHoldThenDelete`, `TestVerificationCase_NicatReportClosesCase`) |
| nic.at case defaults (21 and 30 days) and `pending`/`serverHold` info display | EVT-07 | [Verification cases](how-to-nicat-deletion.md#verification-cases) | [`examples/admin/verification_case_test.go`](../examples/admin/verification_case_test.go) (`TestVerificationCase_NicatDefaultsHoldThenDelete`) |
| InterNetX case and transfer notifications (`caseVerificationNotify`, `foa3Notify`) | EVT-08 | [InterNetX case notification](how-to-polling.md#internetx-case-notification), [foa3Notify](how-to-transfers.md#foa3notify-on-transfer-requests) | [`examples/admin/verification_case_test.go`](../examples/admin/verification_case_test.go) (`TestVerificationCase_InternetxPollCarriesNotify`), [`examples/admin/poll_format_test.go`](../examples/admin/poll_format_test.go) (`TestPollFormat_InternetxTransferFoa3Notify`) |
| Registry-specific poll message formats per profile | EVT-10 | [Poll formats](how-to-polling.md#poll-formats) | [`examples/admin/poll_format_test.go`](../examples/admin/poll_format_test.go) (`TestPollFormat_NicatCaseMessage`, `TestPollFormat_EuridSuspendPollData`) |
| Pending actions answered with 1001 and resolved later | EVT-11 | [Pending actions (1001)](how-to-polling.md#pending-actions-1001) | [`examples/admin/pending_actions_test.go`](../examples/admin/pending_actions_test.go) (`TestPendingActions`) |

## EURid deletion and quarantine

| Request | Requirement | Doc section | Sample test |
|---------|-------------|-------------|-------------|
| Accept the `http://www.eurid.eu/xml/epp/` extension namespaces | PROF-17 | [PROF-17](how-to-eurid-deletion.md#prof-17-alias-extension-namespaces) | [`examples/admin/eurid_deletion_test.go`](../examples/admin/eurid_deletion_test.go) (`TestEuridDeletion_ScheduleThenCancel`) |
| Quarantine state after a scheduled delete | PROF-18 | [PROF-18](how-to-eurid-deletion.md#prof-18-quarantine-state-in-info) | [`examples/admin/eurid_deletion_test.go`](../examples/admin/eurid_deletion_test.go) (`TestEuridDeletion_ScheduleAdvanceQuarantine`) |
| Schedule and cancel a delete with `domain-ext:delete` | PROF-25 | [PROF-25](how-to-eurid-deletion.md#prof-25-scheduled-delete-and-cancel) | [`examples/admin/eurid_deletion_test.go`](../examples/admin/eurid_deletion_test.go) (`TestEuridDeletion_ScheduleThenCancel`, `TestEuridDeletion_ScheduleAndCancel`) |
| Quarantine option and a plain delete into quarantine | PROF-26 | [PROF-26](how-to-eurid-deletion.md#prof-26-quarantine-option) | [`examples/admin/eurid_deletion_test.go`](../examples/admin/eurid_deletion_test.go) (`TestEuridDeletion_PlainDeleteQuarantines`) |
| Restore a quarantined domain with renew | PROF-27 | [PROF-27](how-to-eurid-deletion.md#prof-27-restore-by-renew) | [`examples/admin/eurid_deletion_test.go`](../examples/admin/eurid_deletion_test.go) (`TestEuridDeletion_RestoreByRenew`) |
| Purge after quarantine with a poll message | PROF-28 | [PROF-28](how-to-eurid-deletion.md#prof-28-purge-after-quarantine) | [`examples/admin/eurid_deletion_test.go`](../examples/admin/eurid_deletion_test.go) (`TestEuridDeletion_AdvanceToPurged`) |

## nic.at and InterNetX profile fixes, inline nameservers

| Request | Requirement | Doc section | Sample test |
|---------|-------------|-------------|-------------|
| Inline nameservers (`domain:hostAttr`) on create and update | OBJ-09 | [OBJ-09](how-to-domains.md#obj-09-inline-nameservers-hostattr) | [`examples/admin/nicat_internetx_hostattr_test.go`](../examples/admin/nicat_internetx_hostattr_test.go) (`TestHostAttr_CreateInfoUpdate`, `TestHostAttr_OffAnswers2102`, `TestHostAttr_LifecycleDefaults`) |
| Generated nic.at contact handle for the id `auto` | PROF-19 | [PROF-19](how-to-nicat-deletion.md#prof-19-the-auto-contact-handle) | [`examples/admin/nicat_internetx_hostattr_test.go`](../examples/admin/nicat_internetx_hostattr_test.go) (`TestNicat_AutoContactHandle`) |
| Contacts without a password under nicat | PROF-20 | [PROF-20](how-to-nicat-deletion.md#prof-20-contacts-without-a-password) | [`examples/admin/nicat_internetx_hostattr_test.go`](../examples/admin/nicat_internetx_hostattr_test.go) (`TestNicat_EmptyContactAuthInfo`) |
| Scheduled delete at the expiration date (`scheduledate`) | PROF-21 | [PROF-21](how-to-nicat-deletion.md#prof-21-scheduled-delete-at-the-expiration-date) | [`examples/admin/nicat_internetx_hostattr_test.go`](../examples/admin/nicat_internetx_hostattr_test.go) (`TestNicat_ScheduledDeleteExpiration`) |
| The nic.at `withdraw` command | PROF-22 | [PROF-22](how-to-nicat-deletion.md#prof-22-withdraw) | [`examples/admin/nicat_internetx_hostattr_test.go`](../examples/admin/nicat_internetx_hostattr_test.go) (`TestNicat_Withdraw`) |
| InterNetX `domaintransfer` payload and `nackReason` | PROF-23 | [PROF-23](how-to-transfers.md#prof-23-the-domaintransfer-payload) | [`examples/admin/nicat_internetx_hostattr_test.go`](../examples/admin/nicat_internetx_hostattr_test.go) (`TestInternetx_TransferExtensionApplied`) |
| Restore on request, with no report step | PROF-24 | [PROF-24](how-to-dnssec-and-rgp.md#prof-24-restore-on-request) | [`examples/admin/nicat_internetx_hostattr_test.go`](../examples/admin/nicat_internetx_hostattr_test.go) (`TestRestoreOnRequest`) |

Requirement trace note: OBJ-09 asked for inline nameservers on the profiles that use them. The mock enables hostAttr under `--lifecycle-defaults` for nicat and internetx only. EURid stays off on purpose: it uses hostObj and nsgroup and no source shows hostAttr at EURid (ledger row `eurid.hostattr.default`). This narrows the wording of OBJ-09. `--host-attr` still turns it on for any profile.

Delaying only the login (DOC-10): see [Delaying the login](how-to-fault-injection.md#delaying-the-login) and `TestLoginDelay` in [`examples/faults/random_delay_test.go`](../examples/faults/random_delay_test.go).

## DENIC RRI stateful commands

All of these are documentation-based, not OT&E-verified; confidence per rule is in the [evidence ledger](denic-rri-stateful-ledger.md).

| Request | Requirement | Doc section | Sample test |
|---------|-------------|-------------|-------------|
| Create an AuthInfo1 code with an expiry and use it for a provider change | RRI-06 | [AUTHINFO1](how-to-denic-rri.md#authinfo1) | [`examples/rri/authinfo1_test.go`](../examples/rri/authinfo1_test.go) (`TestSampleAuthInfo1`) |
| Request an AuthInfo2 code and read it back | RRI-07 | [AUTHINFO2](how-to-denic-rri.md#authinfo2) | [`examples/rri/authinfo2_test.go`](../examples/rri/authinfo2_test.go) (`TestSampleAuthInfo2`) |
| Provider change with holders, nameservers and DNSKEY | RRI-08 | [CHPROV](how-to-denic-rri.md#chprov) | [`examples/rri/chprov_test.go`](../examples/rri/chprov_test.go) (`TestSampleChProv`) |
| TRANSIT into DENIC administration, then takeover | RRI-09 | [TRANSIT](how-to-denic-rri.md#transit) | [`examples/rri/transit_queue_test.go`](../examples/rri/transit_queue_test.go) (`TestSampleTransit`) |
| QUEUE-READ and QUEUE-DELETE | RRI-10 | [Queue](how-to-denic-rri.md#queue) | [`examples/rri/transit_queue_test.go`](../examples/rri/transit_queue_test.go) (`TestSampleQueue`) |
| DNSKEY on create, update and INFO | RRI-16 | [DNSKEY](how-to-denic-rri.md#dnskey) | [`examples/rri/dnskey_nis2_metrics_test.go`](../examples/rri/dnskey_nis2_metrics_test.go) (`TestSampleDnskey`) |
| NIS 2 verification blocks in INFO | RRI-17 | [NIS 2 verification](how-to-denic-rri.md#nis-2-verification) | [`examples/rri/dnskey_nis2_metrics_test.go`](../examples/rri/dnskey_nis2_metrics_test.go) (`TestSampleVerification`) |
| Prometheus metrics from the RRI mock | RRI-18 | [Metrics](how-to-denic-rri.md#metrics) | [`examples/rri/dnskey_nis2_metrics_test.go`](../examples/rri/dnskey_nis2_metrics_test.go) (`TestSampleMetrics`) |

## Schema validation

| Request | Requirement | Doc section | Sample test |
|---------|-------------|-------------|-------------|
| Reject schema-invalid requests instead of accepting them | XSD-04 | [Request and response](how-to-xsd-validation.md#request-and-response) | [`examples/xsd/reject_invalid_request_test.go`](../examples/xsd/reject_invalid_request_test.go) (`TestMockRejectsSchemaInvalidRequest`, `TestClientRefusesSchemaInvalidRequest`) |

## eppmock docker samples (DOC-08)

Run these with `make test-testcontainers-local`; they need Docker and image 1.5.0 or newer and skip on older images.

| Request | Requirement | Doc section | Sample test |
|---------|-------------|-------------|-------------|
| Settle with eppmock | DOC-08 | [Settle](how-to-seed-and-reset.md#settle) | [`testcontainers/eppmock/samples_docker_test.go`](../testcontainers/eppmock/samples_docker_test.go) (`TestSampleSettle`) |
| Enqueue a message with a payload | DOC-08 | [Enqueue a message with a payload](how-to-polling.md#enqueue-a-message-with-a-payload) | [`testcontainers/eppmock/samples_docker_test.go`](../testcontainers/eppmock/samples_docker_test.go) (`TestSampleEnqueuePayload`) |
| Verification cases (open, report, deadlines after Advance) | DOC-08 | [Verification cases](how-to-nicat-deletion.md#verification-cases) | [`testcontainers/eppmock/samples_docker_test.go`](../testcontainers/eppmock/samples_docker_test.go) (`TestSampleVerificationCase`) |
| Single-object State lookup | DOC-08 | [Look up one object in State](how-to-seed-and-reset.md#look-up-one-object-in-state) | [`testcontainers/eppmock/samples_docker_test.go`](../testcontainers/eppmock/samples_docker_test.go) (`TestSampleStateLookup`) |
| Registry lock, unlock, suspend and reinstate | DOC-08 | [Registry lock and suspension](how-to-polling.md#registry-lock-and-suspension) | [`testcontainers/eppmock/samples_docker_test.go`](../testcontainers/eppmock/samples_docker_test.go) (`TestSampleLockUnlock`, `TestSampleSuspendReinstate`) |
| Contact cleanup | DOC-08 | [Contact cleanup](how-to-contacts.md#contact-cleanup) | [`testcontainers/eppmock/samples_docker_test.go`](../testcontainers/eppmock/samples_docker_test.go) (`TestSampleCleanupContacts`) |
| Approve or deny a pending action | DOC-08 | [Pending actions (1001)](how-to-polling.md#pending-actions-1001) | [`testcontainers/eppmock/samples_docker_test.go`](../testcontainers/eppmock/samples_docker_test.go) (`TestSampleApproveDenyPending`) |

## Planned (not in v1.5)

Requests from the client feedback lists that v1.5 does not ship. They have no doc section and no sample yet.

| Request | Candidate | Status | Notes |
|---------|-----------|--------|-------|
| Limit a runtime fault set to the next connection only (`scope: next-connection` or `scope: all`) | FAULT-F3 | v1.6 candidate | builds on FAULT-03 |
| Start `mock-rri-server` with `--tls` and a self-signed certificate | RRI-F5 | v1.6 candidate | exposes the existing TLS RRI constructor on the CLI, env var, image and eppmock |
| Read the last N frames a client sent, with the result code of each, through `GET /requests` | MOCK-F1 | v1.6 candidate | EPP and RRI admin APIs, plus an eppmock helper |
| Coverage report: commands, extensions and result codes exercised next to everything supported | MOCK-F2 | v1.6 candidate | `GET /coverage`, builds on `epp_mock_commands_total` |
| RGP report sanity checks (`delTime` matches the real delete time, `resTime` after it) | XSD-F1 | v1.6 candidate | schema validation itself shipped as XSD-04 |
| Require a client certificate (`--client-ca`, `--require-client-cert`) | TLS-F1 | v1.6 candidate | EPP first, RRI once RRI-F5 exists |
| A 2101 for `contact:transfer` with the option off that says how to enable it | SESS-F1 | v1.6 candidate | on-by-default was rejected: unset options keep the earlier bytes |
| End a session mid-way: answer 2500 or 2502 and close, or close on an idle timeout | FAULT-F4 | v1.6 candidate | server-initiated session failures |
| PHP, Python and Node helpers like `testcontainers/eppmock` | HELP-F1 | v1.6 candidate | start, wait for ready, ports, admin wrapper |
| A response over 16 KB on demand (for example `--pad-greeting=<bytes>`) | FAULT-F5 | v1.6 candidate | split writes (FAULT-09) cover most of the need |
| Fee and launch extensions in the generic profile | EXT-F1 | v1.6 candidate | fee-1.0 exists only in the internetx profile; launch-1.0 is missing |
| Rate-limit fault (DENIC test environment ACL of 100 requests per minute) | RRI-F1 | v1.6 candidate | RRI |
| Clock-driven NIS 2 verification deadlines for DENIC | RRI-F2 | v1.6 candidate | the nic.at part shipped as EVT-06 and EVT-07 |
| Stateful as the RRI CLI default | RRI-F3 | v1.6 candidate | candidate for a later major version |
| InterNetX pending (1001) jobs with job-result poll messages, and RFC 8590 change-poll | EVT-F1 | v1.6 candidate | no source for job status values |
