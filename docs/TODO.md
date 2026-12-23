# TODO / Known Tech Debt

## OT&E Integration Tests

Provision real OT&E/sandbox accounts for InternetX, NiCAT, and EURid and run `go test -tags integration` against each endpoint. The adapters are wired and the conformance scenarios exist — accounts are the only missing piece.

## In-Process Mock Fault Modes

`MockEPPServer` (pkg/mock/epp) currently lacks `connect_delay` and `hang` modes. These are available in the standalone `cmd/mock-epp-server` via `--connect-delay` and `--login-mode=hang`, but not accessible to unit tests that use the in-process mock directly.

## RRI Logical Mismatch Fault (done)

Done: `--fault-mismatch` works on the RRI mock. In stateful mode CHECK/INFO responses carry the name and it is swapped; in scripted mode the standalone binary appends `Domain`/`Domain-Ace` or `Handle` lines with the swapped name only to CHECK/INFO responses when the option is set (a documented, non-standard extension), and the Go `MockRRIServer.SetFaultMismatch` rewrites name lines already present in scripted responses.

## Stateful DENIC RRI Mock (done)

Done: the stateful core (domains, contacts, redemption, failed window, presets, admin API), AuthInfo1 and AuthInfo2, CHPROV, TRANSIT, the queue, DNSKEY, NIS 2 verification blocks, metrics and the container flow check. Open: contact UPDATE and DELETE and clock-driven NIS 2 deadlines.

## `nbio/xml` Stabilization (done)

Done: the dependency is removed. XML marshalling uses the internal copy in `internal/xmlns` (a copy of nbio/xml, see `internal/xmlns/UPSTREAM`) because stdlib `encoding/xml` drops EPP namespace prefixes (see `internal/xmlns/SPIKE.md`).

## Other

- XSD validation
- OT&E verification
- Launch/fee/org extensions
- EURid extras
- Decrypting TLS in pcap import (Phase 24 rejects TLS captures)
- Lifecycle defaults and the A1-A7 review are done in v1.5; see docs/how-to-dnssec-and-rgp.md
- client_golang and latency histograms
- Scripting hooks in profiles
