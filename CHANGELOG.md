# Changelog

Full notes for each release are in docs/release-notes/. Releases before v1.3.0 are described on the GitHub releases page.

## v1.5.0 - 2026-12-23

Release notes: [docs/release-notes/v1.5.0.md](docs/release-notes/v1.5.0.md)

### Behaviour changes

These are the exceptions to "everything new is off by default". They are visible without setting any option.

- The admin API now starts in every configuration and answers 409 with a reason where a registry is needed (MOCK-13).
- The image `HEALTHCHECK` is new: it runs the `healthcheck` subcommand and auto-detects the EPP or RRI server (INFRA-07).
- The greeting now includes the `dcp` element required by the epp-1.0 schema, in every profile and mode.
- `extValue` `value` now carries an element child (`epp:undef`) instead of bare text.
- `domain:panData` poll messages put `<svTRID>` inside `<domain:paTRID>` in the EPP namespace.
- The Go client writes `<domain:ns>` in domain create and update instead of an unqualified `<ns>`, and writes nothing for an empty list (XSD-09).
- The module declares go 1.26.0 with toolchain go1.26.12.
- `github.com/nbio/xml` is replaced by an internal copy in `internal/xmlns`; marshalled bytes and prefixes are unchanged.
- `/metrics` is served by prometheus/client_golang; every v1.4 series name and label set is kept (OBS-05).
- mock-rri-server prints the random-seed log line after the max-frame-payload line.

None of these is reverted; every other v1.5 option is off by default, see the options table in the release notes.

### Added

- Client schema validation: `epp.WithValidation(registrar.Validation{...})` checks outgoing requests and incoming responses against the embedded IANA schemas. Off unless set; a zero `Validation` warns, `ValidateReject` is opt-in per direction, and a rejected request is never written. Failures are `*registrar.SchemaError`, distinct from `*registrar.EPPError`. Scenario YAML takes `validate: off|warn|reject` or `{requests:, responses:}` at scenario level and per registrar under `overrides:`, and warnings show per step in the text, JSON and JUnit reports (XSD-07, XSD-09).

- Stateful DENIC RRI mock, provider change: CREATE-AUTHINFO1 (client-chosen code, 1 to 30 days), CREATE-AUTHINFO2 (generated code, readable at `GET /domains/{name}/authinfo2`), CHPROV and TRANSIT (move into DENIC administration, `disconnect`), documented with runnable samples in examples/rri (RRI-06 to RRI-09). Documentation-based, not OT&E-verified.
- Stateful RRI queue: QUEUE-READ and QUEUE-DELETE per RegAcc with `authinfo2notify`, `chprovauthinfo` and `authinfoexpire` messages and seedable queues (RRI-10).
- Stateful RRI DNSKEY on CREATE, UPDATE, CHHOLDER, CHPROV and INFO, and seed-only NIS 2 verification blocks in INFO (RRI-16, RRI-17).
- RRI admin API `GET /metrics` with `rri_mock_*` series (RRI-18).
- eppmock: `EPPContainer.LookupDomain`, `LookupContact` and `LookupHost` look up one object in a running container's registry state, with the same matching as `State().Domain/Contact/Host` (names case-insensitive with a trailing dot ignored, contact ids exact); they return the object as raw JSON and whether it was found, and need image 1.5.0 or newer (MOCK-12).
- eppmock `RRIContainer.AuthInfo2`, `Metrics` and `Latency`; module version 0.4.0 prepared, not tagged (RRI-19).
- CI conformance pass: an offline go-rriclient suite over every client action plus a run against the built image, `make test-rri-conformance` (RRI-20).
- Adapter and scenario fields `auth_info_expire`, `disconnect` and `op: chprov` (with `holders`, `general_request`, `abuse_contact`, `nameservers`, `dnskeys`) for the RRI registrar (RRI-22).
- `testcontainers/eppmock/v0.4.0`: eppmock gets `RRIContainer.AuthInfo2`, `Metrics` and `Latency` helpers for the stateful RRI mock (image 1.5.0 or newer), backed by `GET /domains/{name}/authinfo2` and `GET /metrics` on the RRI admin API and `Client.RRIAuthInfo2` in `pkg/mock/admin`.
- Stateful DENIC RRI mock: `mock-rri-server --mode=stateful` (`RRI_MOCK_MODE`) keeps domains and contacts in memory and answers CHECK, INFO, CREATE, UPDATE, CHHOLDER, DELETE, RESTORE and contact commands from that state, with a redemption period, a failed-domain window, a `denic-test` preset, seed files and an admin API (reset, state, clock, settle and `PUT /policy` with `pkg/mock/admin.SetPolicy`). Go tests use `rri.NewSimServer`; eppmock gets `WithRRIStateful`, `WithRRIPreset`, `WithAdmin` and the container helpers `Reset`, `ResetWithSeed`, `AdvanceBy`, `RegistryState` and `SetPolicy` (image 1.5.0 or newer). Everything is off by default and documented in docs/how-to-denic-rri.md and docs/denic-rri-stateful-ledger.md as documentation-based, not OT&E-verified (RRI-01 to RRI-05, RRI-11 to RRI-15).
- mock-rri-server `--fault-mismatch` (`RRI_MOCK_FAULT_MISMATCH`, `fault_mismatch` profile key): successful CHECK and INFO answers carry a swapped name; off by default (RRI-13).
- The admin HTTP layer is split into a shared part used by both mock servers; no behaviour change.
- Verification cases: `POST /domain/verification/open` and `/domain/verification/report`, with `OpenVerificationCase` and `ReportVerificationCase` on the admin client, `SimServer` and eppmock (image 1.5.0 or newer). A case puts `serverHold` on a domain at one deadline and deletes it at another, on the virtual clock, with four always-queued poll messages (template classes `verification_open`, `verification_hold`, `verification_close`, `verification_delete`) and a `case` block in seeds and `/state`. Deadlines are RFC 3339 times or `d`/`h`/`min` offsets. The nicat profile defaults to 21 days to the hold and 30 days after it, shows `pending` and `serverHold` with `actionDate` in domain and registrant contact info, and closes a case on a registrant `verification:update` success report; the internetx profile adds `domainrobot:caseVerificationNotify` to the case messages. Other profiles need explicit deadlines. See docs/how-to-nicat-deletion.md (EVT-06, EVT-07, EVT-08).
- New `--poll-format=generic|profile` option (`EPP_MOCK_POLL_FORMAT`, `WithPollFormat` in `pkg/mock/epp` and eppmock (image 1.5.0 or newer), the profile-file `defaults: poll_format` key): `profile` renders poll messages in the registry's own format (nicat `at-ext-message`, eurid `poll-1.2:pollData`, internetx `domainrobot:foa3Notify` on transfer requests and a `domainrobot:job` extension elsewhere). Off by default (the default `generic` is unchanged) and an invalid value exits 2. See docs/how-to-polling.md (EVT-10, EVT-08).
- New `--quarantine` option (`EPP_MOCK_QUARANTINE`, `WithQuarantine` in `pkg/mock/epp` and eppmock (image 1.5.0 or newer), the profile-file `defaults: quarantine` key and the eurid `--lifecycle-defaults` set); off by default. New poll template class `quarantine_purge`. See docs/how-to-eurid-deletion.md (PROF-26, PROF-28).
- mock-epp-server `--lifecycle-defaults` (`EPP_MOCK_LIFECYCLE_DEFAULTS`, `WithLifecycleDefaults()` in `pkg/mock/epp` and eppmock) applies ledger-backed lifecycle default sets for the nicat, internetx and eurid profiles; off by default, output unchanged without it (PROF-11, PROF-12).
- `none` disables a grace window, transfer lock, delete grace or RGP period in flags, env vars, profile files and options (`GraceNone`); an explicit value, including 0, beats a profile default and the startup log shows the source of each lifecycle value (PROF-13, PROF-14).
- Assumptions A1 to A7 reviewed in docs/how-to-dnssec-and-rgp.md (PROF-15).
- YAML runner step `advance_clock` and lifecycle scenario packs per profile in scenarios/lifecycle (PROF-16).
- mock-epp-server admin API: `GET`, `PUT` and `DELETE /faults` change the fault profile at runtime. `PUT` replaces the profile for connections opened afterwards, `DELETE` clears it, `/reset` leaves it, and a bad body is refused with 400 naming the key (FAULT-03).
- Fault profiles can be limited to login clIDs with `logins`, at profile level and per `per_op` rule. `connect_delay` and `disconnect_at` fire before a login is known and cannot be login-scoped (FAULT-04).
- `login_delay` delays only the login response, before the login outcome is decided (success, denial, hang or disconnect). `response_delay` and per-op delays still skip the greeting and login.
- mock-epp-server: `-fault-profile-yaml` / `EPP_MOCK_FAULT_PROFILE_YAML` take the whole fault profile as inline YAML or base64, with no file (FAULT-05).
- Malformed frame kinds `length_huge`, `zero_length`, `short_header` and `truncate_close` next to `length_overflow` for both servers, with the exact bytes documented in docs/how-to-fault-injection.md (FAULT-06, FAULT-10).
- Per-command malformed frames: a `per_op` rule accepts `malformed_frame` (FAULT-07).
- mock-rri-server: `-malformed-frame`, `-split-writes` and `-rand-seed` (`RRI_MOCK_MALFORMED_FRAME`, `RRI_MOCK_SPLIT_WRITES`, `RRI_MOCK_RAND_SEED`) (FAULT-09, FAULT-11).
- Delay ranges such as `response_delay: 50ms-500ms`, drawn from a per-connection stream seeded by `--rand-seed`, so the Nth connection repeats (FAULT-08).
- mock-epp-server: `-split-writes` / `EPP_MOCK_SPLIT_WRITES` and the `split_writes` profile key write each response in pieces of N bytes with an optional pause (FAULT-09).
- eppmock: `WithFaultProfileYAML`, `WithSplitWrites`, `WithMalformedFrame` and the helpers `Faults`, `SetFaults`, `SetFaultsYAML` and `ClearFaults`.
- Runnable fault samples in examples/faults and a request index in docs/client-test-unblockers.md; docs/how-to-fault-injection.md has a section per feature and a test keeps its snippets identical to the samples (DOC-10).
- `healthcheck` subcommand on mock-epp-server and mock-rri-server and an image `HEALTHCHECK` that auto-detects whether the EPP or the RRI server runs; it needs no configuration: the running server records the address it bound in `/run/epp-mock`, so any `-addr`, env var, `--init` or `--user` works (INFRA-07).
- mock-epp-server: `-seed-yaml` / `EPP_MOCK_SEED_YAML` take the seed as inline YAML or base64, with no file (INFRA-08).
- mock-epp-server: `-tls-cert` / `-tls-key` (`EPP_MOCK_TLS_CERT`, `EPP_MOCK_TLS_KEY`) serve a fixed certificate, `-ca-file` (`EPP_MOCK_CA_FILE`) writes the generated CA, and `GET /ca.pem` on the admin listener returns it, so clients can verify the server (INFRA-09).
- `pkg/mock/admin`: a standard-library-only client for the admin API, one method per endpoint (MOD-07).
- eppmock: `WithSeedYAML`, `WithTLSFiles` and the helpers `CA` and `CAPool`.
- Sample tests in examples/ci for the healthcheck, inline seed, verified TLS and the admin client, with docs in docs/how-to-docker-mock.md and docs/how-to-testcontainers.md (DOC-10).
- Per-registrar reset: `POST /reset?registrar=ID`, `Sim.ResetRegistrar` and the admin client and eppmock `ResetRegistrar` close and rebuild one registrar's registry under `--state-scope registrar` (STATE-07).
- `GET /sessions` and `Sessions()` report cumulative logins, logouts, disconnects and active sessions per registrar (MOCK-10).
- `WithLogger` and `WithLogOutput` route simulator logs to the test log (MOCK-11).
- State lookups `Domain`, `Contact` and `Host` return one object without scanning the dump (MOCK-12).
- `PUT /auth/{clID}` changes a strict-auth password at runtime, and the admin API now starts in every configuration, answering 409 with a reason where a registry is needed (MOCK-13).
- `POST /settle` and `Settle()` apply due transfer approvals and lifecycle events without a dummy command (LIFE-10).
- Admin client and eppmock methods `ResetRegistrar`, `Settle`, `Sessions` and `SetPassword`; runnable samples in examples/admin with docs in docs/how-to-seed-and-reset.md and docs/observability.md.
- mock-epp-server `/metrics` command latency histogram `epp_mock_command_duration_seconds{command,result_class}` with 16 fixed buckets from 50 microseconds to 5 seconds; it measures wall time from frame read to response write, including injected delays (OBS-06).
- `SimServer.Latency()` and eppmock `Latency(ctx)` (image >= 1.5.0) return a typed snapshot; `pkg/mock/admin` gains `LatencySnapshot` and `ParseLatency`. Runnable sample in examples/admin, docs in docs/observability.md (OBS-07).
- `make size-check` and scripts/size-budget.txt cap the size of both release binaries in CI (OBS-08).
- Poll messages with a payload: `POST /poll/enqueue` accepts `resData`, `ext`, `panData` (with `clTRID` and `svTRID`), `transfer` and `qDate`, with `EnqueueMessage` on the admin client, `SimServer` and eppmock (image 1.5.0 or newer); seed messages take `ext`. Payload XML is checked for well-formedness and bound prefixes and refused with 400 otherwise; the old two-field body behaves as before (EVT-09).
- Registry lock and unlock, `POST /domain/lock`, `/domain/unlock`, with `LockDomain` and `UnlockDomain` on the admin client, `SimServer` and eppmock. A lock adds the three `server*Prohibited` statuses, remembers which it added, and queues a `registry_lock` or `registry_unlock` poll message; seeds and `/state` carry `registryLock` and `registryLockOwned` (EVT-01).
- Registry suspension and reinstatement, `POST /domain/suspend`, `/domain/reinstate`, with `SuspendDomain` and `ReinstateDomain`; `serverHold` only, no block on client commands, with `suspend` and `reinstate` poll messages and the seed keys `suspended` and `holdPreset` (EVT-02).
- Contact cleanup: `POST /contacts/cleanup` and `CleanupContacts`, plus `--contact-cleanup-interval` (`EPP_MOCK_CONTACT_CLEANUP_INTERVAL`, `WithContactCleanupInterval`) to run it on the virtual clock. Unreferenced contacts are deleted and the sponsor gets a `contact_cleanup` poll message (EVT-03).
- New `--poll-events` classes `registry_lock`, `registry_unlock`, `suspend`, `reinstate` and `contact_cleanup`, and `--poll-event-pandata` (`EPP_MOCK_POLL_EVENT_PANDATA`, `WithPollEventPanData`) to attach `domain:panData` to the four domain classes. The set of `PollEvents` bits is now 16 bits wide internally (EVT-04).
- The `eurid` profile ships default wording for the five new classes, applied only when a class is enabled; user profiles with `base: eurid` inherit it, and user keys win. The wording is the mock's own (confidence: guess), and the template classes `registry_lock`, `registry_unlock`, `suspend`, `reinstate`, `contact_cleanup` and `pending_action` are available in profile files (EVT-05).
- Pending actions: `--pending-actions=create,renew,transfer,update|all` (`EPP_MOCK_PENDING_ACTIONS`, `WithPendingActions`) answer 1001 and wait for `POST /pending/approve` or `/pending/deny` (`ApprovePending`, `DenyPending`); the requester gets `domain:panData` with its `clTRID` and the original `svTRID`, and `/state` lists pending actions (EVT-11).
- New `--host-attr` option (`EPP_MOCK_HOST_ATTR`, `WithHostAttr` in `pkg/mock/epp` and eppmock (image 1.5.0 or newer), the profile-file `defaults: host_attr` key): accept inline nameservers (`domain:hostAttr`) on domain create, update and info, one form per domain, with `nsAttr` in seed and `/state`. Off by default, which still answers 2102. See docs/how-to-domains.md (OBJ-09).
- New `--restore-mode=report|request` option (`EPP_MOCK_RESTORE_MODE`, `WithRestoreMode` in `pkg/mock/epp` and eppmock (image 1.5.0 or newer), the profile-file `defaults: restore_mode` key): `request` restores a domain on `rgp:restore op="request"` with no report step. Off by default (the default `report` is unchanged). An invalid value exits 2. See docs/how-to-dnssec-and-rgp.md (PROF-24).
- `--lifecycle-defaults` now also sets the poll format to `profile` for the nicat, eurid and internetx profiles (behaviour change under that switch), so users who combine `--poll-events` with `--lifecycle-defaults` get registry-formatted messages. Set `--poll-format=generic` to keep the old messages.
- `--lifecycle-defaults` now also turns hostAttr on for the nicat and internetx profiles (behaviour change under that switch; eurid stays off). The restore mode stays `report` in every built-in set.
- Everything above is off by default: with none of the new options set, responses, svTRID numbering and `/state` output are byte-identical to the previous behaviour, which the compat tests pin (EVT-09, EVT-11, EVT-01 to EVT-05).
- eppmock: the new options and helpers need image 1.5.0 or newer.
- New XSD validation options on mock-epp-server, all off by default (unset keeps the v1.4 bytes): `--validate-responses` (`EPP_MOCK_VALIDATE_RESPONSES`) checks every generated response and logs and counts failures, `--validate-responses-include-replay` also checks replayed and fixture responses, `--validate-requests=off|warn|reject` (`EPP_MOCK_VALIDATE_REQUESTS`) checks every request and in `reject` answers 2001 with an `extValue`, and `--xsd-dir` (`EPP_MOCK_XSD_DIR`) loads extra schemas, replacing a bundled one with the same `targetNamespace`. A bad value or an unloadable schema exits 2. In Go: `epp.WithValidateResponses`, `WithValidateReplayedResponses`, `WithValidateRequests`, `WithXSDDir`, and `eppmock.WithValidateResponses`, `WithValidateReplayedResponses`, `WithValidateRequests`, `WithXSDDir` (image 1.5.0 or later). The Go client option `WithValidation` and `*registrar.SchemaError` and the scenario key `validate:` (off by default) are listed above; the client does not load `--xsd-dir` schemas. See docs/how-to-xsd-validation.md (XSD-01 to XSD-10).
- New `/metrics` series `epp_mock_xsd_failures_total{direction,outcome}`, present only when a validation option is enabled, so a default start exports the v1.4 series.
- `make test-xsd` and a CI step validate every golden transcript, the poll payloads and the generated frames against the IETF core schemas, so a core namespace error fails the build (XSD-10).

### Fixed

- The Go client wrote the `domain:ns` wrapper of domain create and update as an unqualified `<ns>` element, which no registry schema accepts. It now writes `<domain:ns>`, and an empty nameserver list writes nothing instead of an empty `<ns></ns>`. This changes client bytes for domain:create and domain:update with nameservers; the affected v1.4.0 client goldens carry hash-pinned rows in scripts/golden-exceptions.txt (XSD-09).
- The simulator no longer writes an empty `upID` in info responses for objects changed by the system (clock-driven renew or expiry) (XSD-03).
- docs/how-to-denic-rri.md no longer says TRANSIT transfers a domain immediately, that AUTHINFO2 redeems a code or that the AUTHINFO1 reply carries the code; TRANSIT is a move into DENIC administration and `op: request` is a convenience mapping (RRI-21).
- Schema fix: the greeting now includes the `dcp` element that the epp-1.0 schema requires, in every profile and mode. A client that reads the greeting sees an extra element after `svcMenu`; no flag controls it.
- Schema fix: `extValue` `value` now carries an element child (`epp:undef` holding the offending text), as the epp-1.0 schema requires; it used to hold bare text. A client that reads the offending item must read the text inside the child; the `reason` text is unchanged. No flag controls it.
- `domain:panData` poll messages now put `<svTRID>` inside `<domain:paTRID>` in the EPP namespace, as RFC 5731 section 3.3 (`epp:trIDType`) requires; it was `<domain:svTRID>`, which strict clients such as instant-epp reject.

### Profile fixes

- eurid (PROF-17): the eurid profile accepts the `http://www.eurid.eu/xml/epp/` forms of contact-ext-1.3 and 1.4, domain-ext-2.4 and 2.6 and authInfo-1.1 at login and in commands, also under strict services. The greeting is unchanged. Needs --lifecycle-defaults: no.
- eurid (PROF-25): the eurid profile handles `domain-ext:delete` schedule and cancel; they were refused or ignored before. Behaviours chosen by the mock without a source (confidence guess): a quarantine delete answers 1000, a restore rolls exDate forward by whole years when it is still past, a second schedule replaces the first, delDate accepts a date or a dateTime, and `quarantine` with an RGP or delete grace is a startup error (exit 2). Needs --lifecycle-defaults: no.
- eurid (PROF-18, PROF-26): under `--lifecycle-defaults` the eurid profile now quarantines on delete and on expiry for 40 days, with `domain-ext:infData` showing quarantined, availableDate and deletionDate. A renew by the sponsor restores the domain (PROF-27); the end of the period purges it with one `quarantine_purge` poll message (PROF-28). Needs --lifecycle-defaults: yes (or the explicit --quarantine option).
- nicat (PROF-19): the nicat profile generates the contact handle when `contact:create` carries the id `auto` (for example `K7Q2M9-NICAT`, reproducible with `--rand-seed`); it used to create a contact literally named `auto`. Other profiles are unchanged. See docs/how-to-nicat-deletion.md. Needs --lifecycle-defaults: no.
- nicat (PROF-20): the nicat profile accepts an empty contact password on create and update and stores no authInfo; a contact transfer on such a contact answers 2202. Other profiles still answer 2003 for a blank password. Behaviours without a source are marked guess in the ledger. Needs --lifecycle-defaults: no.
- nicat (PROF-21): the nicat profile honours `at-ext-domain:delete` with `scheduledate` `expiration`: the domain stays until exDate and is deleted then, ahead of autorenew; it used to be deleted at once. `now` and a delete with no extension still delete at once. Needs --lifecycle-defaults: no.
- nicat (PROF-22): the nicat profile handles the `withdraw` command, moving the domain and its hosts to the pseudo-registrar `nic.at`; it used to answer 2001. Other profiles still answer 2001. Needs --lifecycle-defaults: no.
- internetx (PROF-23): the internetx profile applies `domainrobot:domaintransfer` (nameservers, registrant, contacts) when a transfer completes, and validates and records `domainrobot:nackReason` (1 to 6) on reject, adding it to the reject poll text. Without the elements the output is unchanged. See docs/how-to-transfers.md. Needs --lifecycle-defaults: no.
- nicat and internetx (OBJ-09): `--lifecycle-defaults` now also turns hostAttr on (eurid stays off). Needs --lifecycle-defaults: yes (`--host-attr` is the explicit option).
- nicat, eurid and internetx (EVT-10): `--lifecycle-defaults` now also sets the poll format to `profile`. Needs --lifecycle-defaults: yes (`--poll-format=generic` keeps the old messages).

### Changed

- `fault_mismatch` in a fault profile used with mock-rri-server now takes effect (it was ignored before).
- The generated TLS certificate is now a leaf signed by a generated CA; the leaf is no longer a CA itself. It is valid for `localhost`, `127.0.0.1`, `::1`, the hostname and the `-san` names.
- `connect_delay` now starts after the TLS handshake instead of before it, so health probes are never delayed.
- A `split_writes` rule scoped with `logins` never splits the greeting or the response to an unknown login; it applies once the login ID is known. An unscoped split covers the greeting.
- In stateful mode a fault delay now sleeps outside the command lock, so a delayed command no longer blocks `/reset` or other connections. A reset during a delay closes the sleeping connection.
- mock-epp-server: errors from the new inline inputs (`-fault-profile-yaml`, `-seed-yaml`, `-split-writes`, and using a file together with its inline form) exit 2. Existing fault-profile and fault-flag errors still exit 1 as in v1.4.
- mock-rri-server: the random-seed log line is now printed after the max-frame-payload line.
- `fault.LoadProfile` (profile files) still accepts unknown keys for v1.4 compatibility; inline YAML, `PUT /faults` and `fault.LoadProfileStrict` reject them with an error naming the key.
- `Advance`, `AdvanceBy` and `SetClock` now apply due transfer auto-approvals immediately whenever a transfer window (including the CLI default 15s) or a lifecycle option is on; previously the approval was applied by the next command. With `--transfer-window=0` and no lifecycle option nothing changes. The poll message order seen by clients does not change because commands already settled first.
- eppmock admin helper errors are now prefixed `eppmock: admin METHOD PATH: status N: ...`.
- eppmock: the new fault, seed and TLS options and the `Faults`, `SetFaults`, `ClearFaults` and CA helpers need image 1.5.0 or newer.
- Release workflow: the Docker Hub overview PATCH URL can be overridden with the repository variable `DOCKERHUB_PATCH_URL`; the default is unchanged.
- Release docs: the Docker Hub release token needs only the Read & Write scope. On v1.5.0-rc.1 it published the image and wrote the overview through the default PATCH URL; RELEASING.md documents the minimum scope.
- The module now declares go 1.26.0 with toolchain go1.26.12, so consumers on any Go 1.26 release can import the in-process simulator without a toolchain upgrade.
- The exported `XMLName` fields in `pkg/epp/xml` now have the type of an internal XML package instead of `github.com/nbio/xml.Name`. This is technically a breaking change but practically invisible: the fields were never set by callers and field access is unchanged.
- `github.com/nbio/xml` is no longer a dependency; its source is carried in `internal/xmlns` with LICENSE and an UPSTREAM record. Marshalled bytes are unchanged.
- The binary's `/metrics` is now served by prometheus/client_golang from a private registry behind the admin token; every v1.4 series name and label set is kept (OBS-05).
- The release `mock-epp-server` binary grows from 16552098 to 19042466 bytes (linux/amd64, stripped) because of client_golang; `mock-rri-server` is unchanged at 5439650 bytes.
- The in-process simulator packages do not import client_golang, but the root go.mod now lists it as a requirement, so it appears in the module graph and go.sum of library consumers (it is not compiled or linked into them). This also raised testify to v1.12.1.

## v1.4.0 - 2026-12-16

Release notes: [docs/release-notes/v1.4.0.md](docs/release-notes/v1.4.0.md)

### Added

- Go client: optional `registrar.SecDNSManager` (`UpdateSecDNS`) and `registrar.RGPRestorer` (`RestoreRequest`, `RestoreReport`) interfaces implemented by the generic EPP adapter and the internetx, nicat and eurid wrappers; `DomainCreateRequest.SecDNS`, `DomainResult.SecDNS` and `RGPStatus`; RRI/DENIC do not implement them (CLNT-01, CLNT-02, CLNT-03).
- `registrar.ErrUnsupported` returned when secDNS or RGP is used without the extension opted in via the registrar `extensions:` list; login is unchanged unless opted in (CLNT-05).
- YAML ops `secdns_domain` and `restore_domain`, a `secdns:` block on `create_domain`, `expect: {unsupported: true}` and dotted `expect.fields` paths such as `SecDNS.DS.0.KeyTag` (CLNT-04).
- Conformance scenarios `secdns_lifecycle.yaml` and `rgp_restore.yaml` against the stateful sim.
- `testcontainers/eppmock/v0.3.0`: module version bump for the Phase 19 options and helpers below.
- eppmock: `WithEnv` and value-aware conflict detection; identical values across WithArgs, WithEnv and typed options are now accepted, differing values return `ErrArgConflict` (DEBT-09).
- eppmock: `WithRGP`, `WithClock`, `WithTransferWindow`, `WithDeleteGrace` (MOD-01).
- eppmock: admin helpers `Advance`, `AdvanceBy`, `SetClock`, `Enqueue`, `RegistryState` and `ErrAdminDisabled` (MOD-02).
- eppmock: `WithSeedBytes`, `WithFixturesBytes`, `WithReplayBytes` (MOD-03).
- eppmock: `WithRecord`, `RecordRedact` and `Recording`; `Recording` ends the container (MOD-04).
- eppmock: version gate rule documented and tested; `WithRecord` needs image >= 1.4.0, the other new options 1.3.0 (MOD-05).
- Container smoke test covers transfer, poll and the admin clock (DEBT-08).
- make test-compat: permanent v1.3 compatibility guard (golden files identical to tag v1.3.0, stateful transcripts per built-in profile).
- Wire tests for secDNS and RGP under the nicat and internetx profiles (test-only).
- eppsim/epp DefaultTransferWindow (15s); the library TransferWindow default stays 0, documented.
- EPP_MOCK_SAN sets the generated certificate's extra SANs (same comma-separated format as -san; flag overrides env).
- Release workflow (.github/workflows/release.yml): a vX.Y.Z or vX.Y.Z-rc.N tag runs the CI checks, publishes the amd64+arm64 image, verifies it, moves latest (stable only), pushes the eppmock module tag (stable only), creates the GitHub release from this CHANGELOG and updates the Docker Hub overview (REL-06, REL-07, REL-08).
- make release now runs preflight plus the local tests, pushes the tag and follows the workflow; --local keeps the full local publish; X.Y.Z-rc.N versions are accepted (REL-09).
- scripts/dockerhub-overview.sh (check, sync, readback) and make check-overview; PR CI fails when docs/dockerhub.md has no paste marker or is over 24000 bytes (REL-07).
- Weekly nightly job (.github/workflows/nightly.yml) tests the newest published stable image and opens a nightly-failure issue on failure (REL-10).
- LIFE-01: `--transfer-lock` (`EPP_MOCK_TRANSFER_LOCK`) refuses transfer requests with 2304 for a period after create or transfer. Opt-in; default off.
- LIFE-02: `--grace` (`EPP_MOCK_GRACE`, needs `--rgp`) with `--add-grace`, `--renew-grace`, `--autorenew-grace`, `--transfer-grace` (`EPP_MOCK_ADD_GRACE` and so on) adds addPeriod, renewPeriod, autoRenewPeriod and transferPeriod as `rgp:rgpStatus`. Opt-in; default off.
- LIFE-03: a delete inside the addPeriod purges the domain at once; policy for delete in the other windows is in docs/how-to-dnssec-and-rgp.md.
- LIFE-04: `--exdate-mode off|autorenew|expire` (`EPP_MOCK_EXDATE_MODE`) auto-renews or expires domains when the virtual clock passes exDate. Default `off`.
- LIFE-05: one unified event loop; advancing the clock in one jump or many steps gives the same registry state and poll queue.
- LIFE-06: `--poll-events purge,expiry,autorenew,restore,status|all` (`EPP_MOCK_POLL_EVENTS`) enqueues server-initiated poll messages, with `domain:panData` for purge and restore. Default none.
- LIFE-07: `--contact-transfer` (`EPP_MOCK_CONTACT_TRANSFER`) enables `contact:transfer` with `contact:trnData` and `contact:trDate`. Default off (2101, as in v1.3).
- LIFE-08: seeds, `/state` export and snapshots carry grace windows, contact trDate, pending contact transfers and panData (`grace`, `trDate`, `contactTransfers`, `panData` keys); a seeded past-exDate domain is replayed lazily by the first command.
- LIFE-09: all nine settings are available as flags, `EPP_MOCK_*` env vars, eppmock options (`WithGrace`, `WithExdateMode`, `WithTransferLock`, `WithContactTransfer`, `WithPollEvents`, need image >= 1.4.0) and `epp.NewSimServer` options. Every default keeps v1.3 behaviour; everything is opt-in.
- `GET /metrics` on the admin listener: Prometheus text, bearer-token protected, counters not reset by `/reset`, no client-supplied label values; see docs/observability.md (OBS-01, OBS-02, OBS-03).
- eppmock: `Metrics(ctx)` returns the raw scrape body, gated at image 1.4.0 (OBS-04).
- `--profile-file` / `EPP_MOCK_PROFILE_FILE`: user-defined profile YAML with base inheritance; eppmock `WithProfileFile` and `WithProfileFileBytes` (PROF-07, PROF-10).
- Profile files can set lifecycle defaults (grace, exdate mode, transfer lock, contact transfer, RGP); explicit flags, env vars and options win (PROF-08).
- Profile files can set poll message templates per class; wording is user-defined and unverified (PROF-09).
- `mock-epp-server recording import --format pcap` (also detected by `--format auto`) imports plaintext pcap and pcapng captures with TCP reassembly, resync after loss, per-flow report and repeatable `--port`; TLS captures are rejected with a pointer to proxy mode (REC-05, REC-06).
- The mock binary now links github.com/gopacket/gopacket (pure Go); the image remains static (CGO_ENABLED=0).

### Fixed

- NewSimServer now fails when WithReplayStrict is used without a replay source (matches the CLI).
- Internal: mock-epp-server startup refactored into run(args) int (no behaviour change).
- mock-epp-server: when the admin listener cannot bind, the process now exits non-zero and leaves no --record file behind (previously exit 0 with an empty recording).

### Changed

- BREAKING for scripts: `docker build .` now builds the mock-server image (default stage `mock-servers`); the conformance runner needs `docker build --target conformance .` (DEBT-07).
- BREAKING for scripts: with --upstream (proxy mode) mock-epp-server now exits 2 when any simulator-only flag is passed explicitly: --max-sessions, --max-objects, --max-queue, --max-check-names, --max-ds-records, --auth, --auth-file, --strict-services, --state-scope, --clock-start, --clock, --rand-seed, --delete-grace, --rgp, --rgp-redemption, --rgp-pending-delete, --rgp-pending-restore, --transfer-window, --poll-piggyback, --admin-token, and --mode stateful. Previously these were silently ignored. Settings supplied only via EPP_MOCK_* env vars log a warning instead.
- ci.yml is reusable through workflow_call; the Docker builder stage cross-compiles for the target platform; GitHub release notes no longer need docs/release-notes/vX.Y.Z.md.

## v1.3.0 - 2026-12-14

- Behaviour change: `mock-epp-server` now defaults to a stateful registry simulator (sessions, result codes, in-memory contacts, hosts and domains). `--mode=stateless` or `EPP_MOCK_MODE=stateless` restores the v1.2.2 responses byte for byte.
- Behaviour change: an idle timeout (`--idle-timeout`) replaces the fixed 5-minute connection lifetime; new limits and input guards; namespace-aware fault matching; the `latest` image tag is now stateful.
- Domain lifecycle, poll queue and transfers (auto-approval after `--transfer-window`), secDNS-1.1 and the RFC 3915 redemption grace period.
- Seed files, `Reset`, an opt-in admin API, a virtual clock and deterministic output.
- Response fixtures, record and replay (including a recording proxy), and documentation-based registry profiles (`nicat`, `internetx`, `eurid`).
- `--version` and an image version label.
- `testcontainers/eppmock/v0.2.0`: typed options for the new features, `Reset` and `AdminAddr`, `ErrImageTooOld`, `ErrArgConflict` and `ErrEPPOnly`, readiness on log line plus port, default image `riftcell/epp-mock:v1.3.0`.

Full notes: [docs/release-notes/v1.3.0.md](docs/release-notes/v1.3.0.md)
