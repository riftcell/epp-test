# Changelog

Full notes for each release are in docs/release-notes/. Releases before v1.3.0 are described on the GitHub releases page.

## Unreleased (v1.4.0)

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
