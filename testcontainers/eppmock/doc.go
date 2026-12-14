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
// testcontainers/eppmock/vX.Y.Z; the current release is v0.2.0.
//
// # Options
//
// These options work with any image:
//
//   - WithImage sets the image reference.
//   - WithArgs appends raw server flags.
//   - WithSAN sets -san (EPP only).
//   - WithStartupTimeout sets how long to wait for the server to be ready.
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
// # Admin
//
// WithAdmin is opt-in. The admin HTTP listener uses container port 7702 (the
// AdminPort constant), mapped to a random host port. The token is passed in
// the EPP_MOCK_ADMIN_TOKEN environment variable and is random unless
// WithAdminToken is used. Reset restores the seeded registry. AdminAddr
// returns the host:port for other endpoints such as GET /state; send the token
// from WithAdminToken in an Authorization: Bearer header. Reset and AdminAddr
// return ErrAdminNotEnabled when the container was started without WithAdmin.
//
// # Image version
//
// DefaultImage is pinned to riftcell/epp-mock:v1.3.0. The v1.3 options read
// the org.opencontainers.image.version label of the image and fail with
// ErrImageTooOld when the label is missing or older than 1.3.0, naming the
// option, the required version and the version found. Prerelease builds such
// as 1.3.0-dev+sha count as 1.3.0.
//
// # Conflicts
//
// A flag passed through WithArgs that a typed option also sets fails with
// ErrArgConflict. Recording and proxy flags (-record, -upstream) are only
// available through WithArgs and are not supported by the typed options.
// Using an EPP-only option with RunRRI returns ErrEPPOnly.
//
// # Testing this module
//
// The module tests start DefaultImage unless the EPPMOCK_IMAGE environment
// variable names another image. From the repository root, make
// test-testcontainers-local builds local images and runs the tests against
// them.
package eppmock
