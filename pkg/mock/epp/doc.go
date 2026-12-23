// Package epp provides an in-process EPP mock server for unit testing.
//
// The mock server listens on a random TCP port, handles TLS (including mutual
// TLS), and delivers pre-configured scripted responses to incoming EPP frames.
//
// Scripted response API:
//
//	srv := epp.NewMockEPPServer(t)
//	srv.Expect <- greetingXML      // enqueue scripted response
//	frame := <-srv.Received        // read captured request frame
//
// Fault injection: push MalformedFrameFault or WrongResultCodeFault onto
// srv.Expect; call srv.DropConnection() or srv.SetDelay(d) for transport faults.
//
// Stateful simulator: NewSimServer starts the full stateful simulator (the same engine as the mock-epp-server
// CLI) with the same mutual-TLS CA fields. Where MockEPPServer replays scripted bytes, SimServer parses commands
// and keeps registry state. Control methods: Reset, ResetWithSeed, Now, Advance, AdvanceBy, SetClock, Enqueue,
// SetServerStatus, ClearServerStatus and State; WithAdmin adds the HTTP admin listener (AdminURL).
//
//	sim := epp.NewSimServer(t, epp.WithSeedFile("seed.yaml"))
//	sim.AdvanceBy("+1y")
//	sim.Reset()
//
// WithProfile selects a registry profile ("nicat", "internetx", "eurid"; default "generic"). Named profiles are
// modelled on public registry documentation: documentation-based, not OT&E-verified. WithStrictServices enforces
// login service negotiation.
//
// Lifecycle realism is off by default: WithGrace (needs WithRGP), WithExpiryMode, WithTransferLock,
// WithContactTransfer and WithPollEvents switch on grace statuses, expiry handling, transfer locks, contact
// transfers and server-initiated poll messages. WithHostAttr accepts inline nameservers (hostAttr) and
// WithRestoreMode("request") makes rgp:restore op=request restore at once. WithPollFormat("profile") renders
// poll messages in the registry-specific format instead of the generic one.
//
// Response fixtures (WithFixturesFile, WithFixturesYAML) override matched responses ahead of the stateful core;
// see docs/how-to-fixtures.md.
//
// WithValidateResponses(t) validates every generated response against the embedded EPP schemas and fails t
// through t.Errorf on the first schema-invalid one; WithValidateReplayedResponses adds replay and fixture output.
//
// Each server instance is per-test with automatic t.Cleanup teardown.
// goleak.VerifyTestMain in TestMain detects goroutine leaks across parallel tests.
package epp
