//go:build unit

package eurid_test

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
	"github.com/riftcell/epp-test/pkg/registrar/eurid"
)

// profileFixture starts a strict-services simulator for the eurid profile and returns the raw greeting, a TLS
// config for the adapter and the matching RegistrarConfig.
func profileFixture(t *testing.T, exts []string, opts ...epp_mock.SimOption) (string, *tls.Config, config.RegistrarConfig) {
	t.Helper()
	opts = append([]epp_mock.SimOption{epp_mock.WithProfile("eurid"), epp_mock.WithStrictServices()}, opts...)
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

// TestProfileConsistency_EURid is a self-consistency check of the documentation-based eurid profile against this
// adapter (PROF-06); it does not verify behaviour of the real registry.
func TestProfileConsistency_EURid(t *testing.T) {
	exts := eurid.ExtensionURIs()
	greeting, tlsCfg, cfg := profileFixture(t, exts)

	assert.Contains(t, greeting, "epp-mock eurid: documentation-based, not OT&amp;E-verified")
	for _, u := range exts {
		assert.Contains(t, greeting, "<extURI>"+u+"</extURI>")
	}

	a, err := eurid.NewEURidAdapter(cfg, epp.WithTLSConfig(tlsCfg))
	require.NoError(t, err)
	t.Cleanup(func() { _ = a.Close() })
	ctx := context.Background()
	require.NoError(t, a.Login(ctx), "login under strict services")

	_, err = a.CreateContact(ctx, registrar.ContactCreateRequest{
		ID: "eu-c1", Name: "Jan Peeters", Email: "jan@example.eu", CountryCode: "BE", City: "Leuven", AuthInfo: "secret1",
	})
	require.NoError(t, err, "contact:create with default contact-ext type")

	res, err := a.CreateDomain(ctx, registrar.DomainCreateRequest{
		Name: "consistency-test.eu", Registrant: "eu-c1", AuthInfo: "secret1", Period: 1,
	})
	require.NoError(t, err, "domain:create with domain-ext and nsgroup stub elements")
	assert.Equal(t, "consistency-test.eu", res.Name)

	require.NoError(t, a.Logout(ctx))
}
