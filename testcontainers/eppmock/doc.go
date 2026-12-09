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
// testcontainers/eppmock/vX.Y.Z.
package eppmock
