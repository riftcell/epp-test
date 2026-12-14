//go:build unit

package internetx_test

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
	epp "github.com/riftcell/epp-test/pkg/registrar/epp"
	"github.com/riftcell/epp-test/pkg/registrar/internetx"
)

// profileFixture starts a strict-services simulator for the internetx profile and returns the raw greeting, a TLS
// config for the adapter and the matching RegistrarConfig.
func profileFixture(t *testing.T, exts []string, opts ...epp_mock.SimOption) (string, *tls.Config, config.RegistrarConfig) {
	t.Helper()
	opts = append([]epp_mock.SimOption{epp_mock.WithProfile("internetx"), epp_mock.WithStrictServices()}, opts...)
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

// TestProfileConsistency_InterNetX is a self-consistency check of the documentation-based internetx profile against this
// adapter (PROF-06); it does not verify behaviour of the real registry.
func TestProfileConsistency_InterNetX(t *testing.T) {
	exts := []string{"urn:ietf:params:xml:ns:epp:fee-1.0", "urn:org:domainrobot:ns:ext-1.0"}
	greeting, tlsCfg, cfg := profileFixture(t, exts)

	assert.Contains(t, greeting, "epp-mock internetx: documentation-based, not OT&amp;E-verified")
	for _, u := range exts {
		assert.Contains(t, greeting, "<extURI>"+u+"</extURI>")
	}

	a, err := internetx.NewInternetXAdapter(cfg, epp.WithTLSConfig(tlsCfg))
	require.NoError(t, err)
	t.Cleanup(func() { _ = a.Close() })
	ctx := context.Background()
	require.NoError(t, a.Login(ctx), "login under strict services")

	res, err := a.CheckDomain(ctx, "consistency-test.com")
	require.NoError(t, err)
	require.Len(t, res, 1)
	assert.Equal(t, "consistency-test.com", res[0].Name)

	require.NoError(t, a.Logout(ctx))
}
