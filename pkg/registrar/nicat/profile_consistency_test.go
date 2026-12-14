//go:build unit

package nicat_test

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
	"github.com/riftcell/epp-test/pkg/epp/frame"
	epp_mock "github.com/riftcell/epp-test/pkg/mock/epp"
	"github.com/riftcell/epp-test/pkg/registrar"
	epp "github.com/riftcell/epp-test/pkg/registrar/epp"
	"github.com/riftcell/epp-test/pkg/registrar/nicat"
)

// profileFixture starts a strict-services simulator for the nicat profile and returns the raw greeting, a TLS
// config for the adapter and the matching RegistrarConfig.
func profileFixture(t *testing.T, exts []string, opts ...epp_mock.SimOption) (string, *tls.Config, config.RegistrarConfig) {
	t.Helper()
	opts = append([]epp_mock.SimOption{epp_mock.WithProfile("nicat"), epp_mock.WithStrictServices()}, opts...)
	sim := epp_mock.NewSimServer(t, opts...)

	clientCert, err := epp_mock.GenerateClientCert(sim.CAKey, sim.CACert)
	require.NoError(t, err)
	tlsCfg := &tls.Config{Certificates: []tls.Certificate{clientCert}, RootCAs: sim.ClientPool, ServerName: "127.0.0.1"}

	conn, err := tls.Dial("tcp", sim.Addr(), tlsCfg)
	require.NoError(t, err)
	require.NoError(t, conn.SetDeadline(time.Now().Add(5*time.Second)))
	raw, err := frame.ReadFrame(conn)
	require.NoError(t, err)
	require.NoError(t, conn.Close())

	host, portStr, err := net.SplitHostPort(sim.Addr())
	require.NoError(t, err)
	port, err := strconv.Atoi(portStr)
	require.NoError(t, err)
	cfg := config.RegistrarConfig{Host: host, Port: port, Username: "reg1", Password: "pw", Extensions: exts}
	return string(raw), tlsCfg, cfg
}

// TestProfileConsistency_NiCAT is a self-consistency check of the documentation-based nicat profile against this
// adapter (PROF-06); it does not verify behaviour of the real registry.
func TestProfileConsistency_NiCAT(t *testing.T) {
	exts := []string{nicat.VerificationNS}
	greeting, tlsCfg, cfg := profileFixture(t, exts)

	assert.Contains(t, greeting, "<svID>epp-mock nicat: documentation-based, not OT&amp;E-verified</svID>")
	for _, u := range exts {
		assert.Contains(t, greeting, "<extURI>"+u+"</extURI>")
	}

	a, err := nicat.NewNiCATAdapter(cfg, epp.WithTLSConfig(tlsCfg))
	require.NoError(t, err)
	t.Cleanup(func() { _ = a.Close() })
	ctx := context.Background()
	require.NoError(t, a.Login(ctx), "login under strict services")

	// One hour before the frozen sim clock (2026-01-01T00:00:00Z): not in the future.
	report := nicat.VerificationReport{
		Result:           "success",
		VerificationDate: time.Date(2025, 12, 31, 23, 0, 0, 0, time.UTC),
		Method:           "ID-Check",
	}
	_, err = a.CreateContact(ctx, registrar.ContactCreateRequest{
		ID: "nic-c1", Name: "Max Mustermann", Email: "max@example.at", CountryCode: "AT", City: "Wien", AuthInfo: "secret1",
		Extensions: map[string]any{nicat.VerificationNS: report},
	})
	require.NoError(t, err, "contact:create with verification:create")

	_, err = a.UpdateContact(ctx, registrar.ContactUpdateRequest{
		ID:         "nic-c1",
		Extensions: map[string]any{nicat.VerificationNS: report},
	})
	require.NoError(t, err, "report-only contact:update with verification:update")

	require.NoError(t, a.Logout(ctx))
}
