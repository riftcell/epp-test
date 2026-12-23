//go:build unit

package lifecycle_test

import (
	"context"
	"crypto/tls"
	"net"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/pkg/config"
	epp_mock "github.com/riftcell/epp-test/pkg/mock/epp"
	"github.com/riftcell/epp-test/pkg/registrar"
	epp "github.com/riftcell/epp-test/pkg/registrar/epp"
	"github.com/riftcell/epp-test/pkg/runner"
)

// packClockStart is the virtual clock start every pack runs from.
var packClockStart = time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)

const seedRegistrant = `
contacts:
  - id: conf-reg
    clID: usr
    postalInfo:
      - type: int
        name: Conf Reg
        addr:
          city: Vienna
          cc: AT
    email: reg@example.test
`

// newPackAdapter connects a GenericEPPAdapter (name "internetx", user "usr") to sim over mutual TLS and logs in
// with the RGP extension opted in.
func newPackAdapter(t *testing.T, sim *epp_mock.SimServer) *epp.GenericEPPAdapter {
	t.Helper()

	clientCert, err := epp_mock.GenerateClientCert(sim.CAKey, sim.CACert)
	require.NoError(t, err, "GenerateClientCert")

	tlsCfg := &tls.Config{
		Certificates: []tls.Certificate{clientCert},
		RootCAs:      sim.ClientPool,
		ServerName:   "127.0.0.1",
	}

	host, portStr, err := net.SplitHostPort(sim.Addr())
	require.NoError(t, err)
	port, err := strconv.Atoi(portStr)
	require.NoError(t, err)

	cfg := config.RegistrarConfig{Host: host, Port: port, Username: "usr", Password: "test-pw-1", Extensions: []string{registrar.RGPNS}}
	adapter, err := epp.NewGenericEPPAdapter("internetx", cfg, epp.WithTLSConfig(tlsCfg), epp.WithValidation(registrar.Validation{Requests: registrar.ValidateReject, Responses: registrar.ValidateReject}))
	require.NoError(t, err, "NewGenericEPPAdapter")
	t.Cleanup(func() { _ = adapter.Close() })

	require.NoError(t, adapter.Login(context.Background()), "Login against sim greeting")
	return adapter
}

// newPackSim starts a simulator on the pack clock with the named profile, seed and optional lifecycle defaults.
func newPackSim(t *testing.T, profile, seed string, lifecycleDefaults bool) *epp_mock.SimServer {
	t.Helper()
	opts := []epp_mock.SimOption{
		epp_mock.WithProfile(profile),
		epp_mock.WithClockStart(packClockStart),
		epp_mock.WithValidateResponses(t),
		epp_mock.WithSeedYAML([]byte(seed)),
	}
	if lifecycleDefaults {
		opts = append(opts, epp_mock.WithLifecycleDefaults())
	}
	return epp_mock.NewSimServer(t, opts...)
}

// clockHook moves the simulator's virtual clock for advance_clock steps.
func clockHook(sim *epp_mock.SimServer) func(context.Context, string) error {
	return func(_ context.Context, spec string) error {
		_, err := sim.AdvanceBy(spec)
		return err
	}
}

// runPack runs a scenario file through a fresh adapter against sim with the clock hook wired.
func runPack(t *testing.T, sim *epp_mock.SimServer, file string) {
	t.Helper()
	sc, err := runner.LoadScenario(file)
	require.NoError(t, err)
	runner.RunScenarioWithOptions(t, file, newPackAdapter(t, sim), runner.Options{
		NoRunIDPrefix: true,
		ResultName:    sc.Name + " (lifecycle)",
		Clock:         clockHook(sim),
	})
}
