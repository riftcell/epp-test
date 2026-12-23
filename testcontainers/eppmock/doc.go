// Package eppmock starts the riftcell/epp-mock Docker image from Go tests
// using Testcontainers.
//
// RunEPP starts the TLS EPP mock server (port 7700) and RunRRI starts the
// plain-TCP DENIC RRI mock server (port 7701). Both return a container whose
// Addr method yields a host:port string for your client under test:
//
//	epp, err := eppmock.RunEPP(ctx, eppmock.WithArgs("--response-delay=100ms"))
//	if err != nil {
//		t.Fatal(err)
//	}
//	testcontainers.CleanupContainer(t, epp)
//	addr, err := epp.Addr(ctx)
//
// This is a separate Go module so the root module carries no Docker
// dependencies. Release tags for this module are prefixed
// testcontainers/eppmock/vX.Y.Z; the current release is v0.4.0.
//
// # Options
//
// These options work with any image:
//
//   - WithImage sets the image reference.
//   - WithArgs appends raw server flags.
//   - WithSAN sets -san (EPP only).
//   - WithStartupTimeout sets how long to wait for the server to be ready.
//   - WithEnv sets EPP_MOCK_* environment variables (see "WithEnv and conflicts").
//
// These options need an image of version 1.3.0 or newer:
//
//   - WithMode sets -mode (ModeStateful or ModeStateless).
//   - WithProfile sets -profile (ProfileGeneric, ProfileNicat, ProfileInternetX, ProfileEURid).
//   - WithSeed sets -seed from a host file.
//   - WithFixtures sets -fixtures from a host file.
//   - WithReplay sets -replay from a host file.
//   - WithReplayStrict sets -replay-strict; it requires WithReplay.
//   - WithClockStart sets -clock-start.
//   - WithStateScope sets -state-scope (ScopeGlobal, ScopeRegistrar, ScopeConnection).
//   - WithAdmin sets -admin-addr and publishes the admin port.
//   - WithAdminToken sets a fixed admin token; it requires WithAdmin.
//   - WithRGP sets the redemption grace period lengths (RGPPeriods).
//   - WithClock sets -clock (ClockFrozen or ClockRunning).
//   - WithTransferWindow sets -transfer-window.
//   - WithDeleteGrace sets -delete-grace.
//   - WithSeedBytes, WithFixturesBytes and WithReplayBytes pass in-memory content.
//
// This option needs an image of version 1.4.0 or newer:
//
//   - WithRecord starts the server's self-tap recording; see "Recording".
//
// These options need an image of version 1.5.0 or newer:
//
//   - WithFaultProfileYAML sets an inline fault profile (EPP only).
//   - WithSeedYAML sets inline seed YAML (EPP only); it excludes WithSeed and WithSeedBytes.
//   - WithSplitWrites writes each response in chunks (EPP and RRI).
//   - WithMalformedFrame corrupts responses (EPP and RRI); on EPP it conflicts with WithFaultProfileYAML.
//   - WithTLSFiles serves a fixed certificate and key (EPP only); it conflicts with WithSAN.
//
// A stateful server with a seed, reset between tests:
//
//	epp, err := eppmock.RunEPP(ctx,
//		eppmock.WithMode(eppmock.ModeStateful),
//		eppmock.WithSeed("testdata/seed.yaml"),
//		eppmock.WithAdmin(),
//	)
//	if err != nil {
//		t.Fatal(err)
//	}
//	testcontainers.CleanupContainer(t, epp)
//	// ... run a test that changes registry state ...
//	if err := epp.Reset(ctx); err != nil {
//		t.Fatal(err)
//	}
//
// # File inputs
//
// WithSeed, WithFixtures and WithReplay each take one host file. It is copied
// into the container as /etc/epp-mock/seed.yaml, /etc/epp-mock/fixtures.yaml
// and /etc/epp-mock/replay.yaml, and the matching flag points at that path.
// WithFixtures takes a single YAML file. A missing file or a directory fails
// before the container starts.
//
// # In-memory content
//
// WithSeedBytes, WithFixturesBytes and WithReplayBytes copy the slice when the
// option is built and place it at the same container paths as the path forms.
// A bytes form and the matching path form are mutually exclusive and return
// ErrArgConflict. WithReplayStrict works with either replay form.
//
// # Admin
//
// WithAdmin is opt-in. The admin HTTP listener uses container port 7702 (the
// AdminPort constant), mapped to a random host port. The token is passed in
// the EPP_MOCK_ADMIN_TOKEN environment variable and is random unless
// WithAdminToken (or EPP_MOCK_ADMIN_TOKEN in WithEnv) is used. AdminAddr
// returns the host:port for other endpoints such as GET /state; send the token
// in an Authorization: Bearer header.
//
// # Admin helpers
//
// Helpers on EPPContainer call the admin API for you:
//
//   - Reset restores the seeded registry.
//   - Advance moves the virtual clock by a time.Duration.
//   - AdvanceBy moves it by a calendar spec such as "+1y" or "+2m". In the
//     server's duration grammar "m" means month; use "60s" or "min" for minutes.
//   - SetClock sets the virtual clock to a time.Time.
//   - Enqueue adds a poll message for a registrar and returns the message id.
//   - RegistryState returns the registry state of a registrar as
//     json.RawMessage. It is not called State because that would shadow the
//     embedded container State method.
//   - Metrics returns the raw Prometheus text from GET /metrics, unparsed. It
//     needs an image of version 1.4.0 or newer and returns ErrImageTooOld
//     otherwise.
//
// All of them, and AdminAddr, return ErrAdminDisabled (the same value as
// ErrAdminNotEnabled) when the container was started without WithAdmin.
//
//	raw, err := epp.RegistryState(ctx, "registrar1")
//	if err != nil {
//		t.Fatal(err)
//	}
//	var st map[string]any
//	if err := json.Unmarshal(raw, &st); err != nil {
//		t.Fatal(err)
//	}
//
// # Fault and CA helpers
//
// These helpers need WithAdmin and an image of version 1.5.0 or newer (since
// v1.5.0):
//
//   - Faults returns the fault profile in effect.
//   - SetFaults and SetFaultsYAML replace it; connections opened afterwards use
//     the new profile and Reset does not clear it.
//   - ClearFaults removes it.
//   - CA returns the PEM of the CA that signed the generated server
//     certificate, and CAPool returns it as a *x509.CertPool for
//     tls.Config.RootCAs. Both fail with the server's 404 message when
//     WithTLSFiles is used, because a fixed pair has no generated CA.
//
// They call the standard-library client in
// github.com/riftcell/epp-test/pkg/mock/admin, which you can also use directly
// against any running mock-epp-server.
//
// # Recording
//
// WithRecord(RecordRedact(...)) starts the server's self-tap into a writable
// directory of the image. Recording ends the container: Recording(ctx) stops it
// with SIGTERM so the file is complete, copies the recording out and returns
// the bytes. A second call returns the cached bytes. After Recording, Addr and
// the admin helpers no longer work. Redaction defaults to RedactStrict;
// RedactNone stores unredacted data (the server warns on stderr). WithRecord
// always passes -redact explicitly, so a different EPP_MOCK_REDACT in WithEnv
// is a conflict instead of a weaker setting.
//
// # Image version
//
// DefaultImage is pinned to riftcell/epp-mock:v1.5.0. Options read the
// org.opencontainers.image.version label of the image and fail with
// ErrImageTooOld when the label is missing or older than the option's minimum,
// naming the option, the required version and the version found. Prerelease
// builds such as 1.3.0-dev+sha count as 1.3.0.
//
// # Version gate rule
//
// An option is gated at the first release whose server understands the flag,
// env var, admin endpoint or feature it uses. Options for things that exist in
// v1.3.0 stay at 1.3.0; anything first shipped in v1.4 needs 1.4.0 and returns
// ErrImageTooOld against older images. DefaultImage v1.5.0 supports WithRecord;
// image v1.3.0 and older still return ErrImageTooOld for it.
//
// # WithEnv and conflicts
//
// WithEnv sets environment variables on the container. A setting given in more
// than one place (WithEnv, WithArgs, a typed option) is accepted when the
// values are identical and fails with ErrArgConflict, naming both sources, when
// they differ; secrets report only that the values differ. Environment names
// outside the settings table pass through untouched. WithAdminToken or
// EPP_MOCK_ADMIN_TOKEN from WithEnv is adopted as the admin token. Using an
// EPP-only option with RunRRI returns ErrEPPOnly.
//
// # Testing this module
//
// The module tests start DefaultImage unless the EPPMOCK_IMAGE environment
// variable names another image. From the repository root, make
// test-testcontainers-local builds local images and runs the tests against
// them.
package eppmock
