//go:build unit

package conformance_test

import (
	"context"
	"crypto/tls"
	"net"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/pkg/config"
	"github.com/riftcell/epp-test/pkg/fault"
	epp_mock "github.com/riftcell/epp-test/pkg/mock/epp"
	"github.com/riftcell/epp-test/pkg/registrar"
	epp "github.com/riftcell/epp-test/pkg/registrar/epp"
	"github.com/riftcell/epp-test/pkg/runner"
)

// Phase 12 (D-21): the same YAML conformance scenarios, run live through the real GenericEPPAdapter against the
// stateful simulator (NewSimServer). The scripted tests in conformance_test.go are unchanged.
//
// Excluded: denic_rri.yaml. RRI is a separate text-based protocol and has no stateful sim (D-21).

// simTestPW is a test-only password that satisfies the schema's pwType (6 to 16 characters).
const simTestPW = "test-pw-1"

// newSimAdapter connects a GenericEPPAdapter (name "internetx", user "usr") to sim over mutual TLS and logs in.
func newSimAdapter(t *testing.T, sim *epp_mock.SimServer) *epp.GenericEPPAdapter {
	t.Helper()
	return newSimAdapterExt(t, sim, nil)
}

// newSimAdapterExt is newSimAdapter with the given extension URIs opted in at login (RegistrarConfig.Extensions).
func newSimAdapterExt(t *testing.T, sim *epp_mock.SimServer, exts []string, opts ...epp.Option) *epp.GenericEPPAdapter {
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

	cfg := config.RegistrarConfig{Host: host, Port: port, Username: "usr", Password: simTestPW, Extensions: exts}
	adapter, err := epp.NewGenericEPPAdapter("internetx", cfg, append([]epp.Option{epp.WithTLSConfig(tlsCfg)}, opts...)...)
	require.NoError(t, err, "NewGenericEPPAdapter")
	t.Cleanup(func() { _ = adapter.Close() })

	require.NoError(t, adapter.Login(context.Background()), "Login against sim greeting")
	return adapter
}

const seedHostParent = `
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
domains:
  - name: conformance.example
    clID: usr
    registrant: conf-reg
    authInfo: seedAuth1
`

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

const seedNegative = `
contacts:
  - id: C-1
    clID: other-registrar
    postalInfo:
      - type: int
        name: Other Reg
        addr:
          city: Vienna
          cc: AT
    email: other@example.test
domains:
  - name: exists.example
    clID: other-registrar
    registrant: C-1
    authInfo: seedAuth2
`

const seedTwoMessages = `
messages:
  - clID: usr
    qDate: "-1d"
    msg: Conformance message 1
  - clID: usr
    qDate: "-1d"
    msg: Conformance message 2
`

// simRow is one non-RRI conformance scenario with the sim state it needs.
type simRow struct {
	file    string
	seed    string
	enqueue []string
	ext     bool // opt in to secDNS-1.1 and rgp-1.0
	rgp     bool // sim runs the RFC 3915 redemption grace period
}

var simRows = []simRow{
	{file: "domain_lifecycle.yaml"},
	{file: "contact_lifecycle.yaml"},
	{file: "host_lifecycle.yaml", seed: seedHostParent},
	{file: "poll_lifecycle.yaml", enqueue: []string{"Conformance message 1", "Conformance message 2"}},
	{file: "negative_tests.yaml", seed: seedNegative},
	{file: "secdns_lifecycle.yaml", ext: true},
	{file: "rgp_restore.yaml", seed: seedRegistrant, ext: true, rgp: true},
}

func TestSimConformance(t *testing.T) {
	rows := simRows
	for _, row := range rows {
		t.Run(row.file, func(t *testing.T) {
			// XSD-03: every response the mock generates must be schema-valid; a failure is a mock bug, never skipped.
			opts := []epp_mock.SimOption{epp_mock.WithValidateResponses(t)}
			if row.seed != "" {
				opts = append(opts, epp_mock.WithSeedYAML([]byte(row.seed)))
			}
			if row.rgp {
				opts = append(opts, epp_mock.WithRGP(true))
			}
			sim := epp_mock.NewSimServer(t, opts...)
			for _, m := range row.enqueue {
				_, err := sim.Enqueue("usr", m)
				require.NoError(t, err)
			}
			var exts []string
			if row.ext {
				exts = []string{registrar.SecDNSNS, registrar.RGPNS}
			}
			adapter := newSimAdapterExt(t, sim, exts)

			sc, err := runner.LoadScenario(row.file)
			require.NoError(t, err)
			// A fresh sim per scenario already isolates runs, so no run-ID prefix is needed.
			runner.RunScenarioWithOptions(t, row.file, adapter, runner.Options{
				NoRunIDPrefix: true,
				ResultName:    sc.Name + " (sim)",
			})
		})
	}
}

// TestSimConformanceResetBetweenScenarios reuses one SimServer for two runs of poll_lifecycle. The scenario drains
// the queue, so the second run only passes because Reset restored the seeded messages.
func TestSimConformanceResetBetweenScenarios(t *testing.T) {
	sim := epp_mock.NewSimServer(t, epp_mock.WithValidateResponses(t), epp_mock.WithSeedYAML([]byte(seedTwoMessages)))
	opts := runner.Options{NoRunIDPrefix: true, ResultName: "poll_lifecycle (sim, reset)"}

	runner.RunScenarioWithOptions(t, "poll_lifecycle.yaml", newSimAdapter(t, sim), opts)

	require.NoError(t, sim.Reset())
	// Reset closes every connection (D-09), so connect and log in again.
	runner.RunScenarioWithOptions(t, "poll_lifecycle.yaml", newSimAdapter(t, sim), opts)
}

// TestSimFaultTolerance mirrors TestFaultTolerance: a malformed frame from the sim must make the adapter return an
// error, never panic. The fault fires on the first post-login response.
func TestSimFaultTolerance(t *testing.T) {
	sim := epp_mock.NewSimServer(t, epp_mock.WithValidateResponses(t), epp_mock.WithFaultProfile(fault.FaultProfile{MalformedFrame: "length_overflow"}))
	adapter := newSimAdapter(t, sim)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()

	_, err := adapter.CheckDomain(ctx, "fault.example")
	assert.Error(t, err, "malformed frame must cause CheckDomain to return a non-nil error")
}
