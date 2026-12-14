# Changelog

Full notes for each release are in docs/release-notes/. Releases before v1.3.0 are described on the GitHub releases page.

## v1.3.0 - 2026-12-14

- Behaviour change: `mock-epp-server` now defaults to a stateful registry simulator (sessions, result codes, in-memory contacts, hosts and domains). `--mode=stateless` or `EPP_MOCK_MODE=stateless` restores the v1.2.2 responses byte for byte.
- Behaviour change: an idle timeout (`--idle-timeout`) replaces the fixed 5-minute connection lifetime; new limits and input guards; namespace-aware fault matching; the `latest` image tag is now stateful.
- Domain lifecycle, poll queue and transfers (auto-approval after `--transfer-window`), secDNS-1.1 and the RFC 3915 redemption grace period.
- Seed files, `Reset`, an opt-in admin API, a virtual clock and deterministic output.
- Response fixtures, record and replay (including a recording proxy), and documentation-based registry profiles (`nicat`, `internetx`, `eurid`).
- `--version` and an image version label.
- `testcontainers/eppmock/v0.2.0`: typed options for the new features, `Reset` and `AdminAddr`, `ErrImageTooOld`, `ErrArgConflict` and `ErrEPPOnly`, readiness on log line plus port, default image `riftcell/epp-mock:v1.3.0`.

Full notes: [docs/release-notes/v1.3.0.md](docs/release-notes/v1.3.0.md)
