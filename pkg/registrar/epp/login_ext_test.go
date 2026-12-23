//go:build unit

package epp_test

import (
	"context"
	"crypto/tls"
	"net"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/internal/eppsim/command"
	"github.com/riftcell/epp-test/pkg/config"
	epp_mock "github.com/riftcell/epp-test/pkg/mock/epp"
	"github.com/riftcell/epp-test/pkg/registrar"
	epp "github.com/riftcell/epp-test/pkg/registrar/epp"
)

// greetingWith builds a greeting advertising the given extension URIs.
func greetingWith(exts ...string) []byte {
	var sb strings.Builder
	for _, e := range exts {
		sb.WriteString("<svcExtension><extURI>" + e + "</extURI></svcExtension>")
	}
	s := string(greetingXML)
	// svcExtension must be inside svcMenu, after objURI entries.
	return []byte(strings.Replace(s, "</svcMenu>", sb.String()+"</svcMenu>", 1))
}

// newExtAdapter is newAdapter with cfg.Extensions and a custom greeting.
// It logs in and returns the login frame the server saw.
func newExtAdapter(t *testing.T, cfgExts []string, greeting []byte) (*epp.GenericEPPAdapter, *epp_mock.MockEPPServer, string) {
	t.Helper()
	srv := epp_mock.NewMockEPPServer(t)
	clientCert, err := epp_mock.GenerateClientCert(srv.CAKey, srv.CACert)
	require.NoError(t, err)
	tlsCfg := &tls.Config{Certificates: []tls.Certificate{clientCert}, RootCAs: srv.ClientPool, ServerName: "127.0.0.1"}
	host, portStr, err := net.SplitHostPort(srv.Addr())
	require.NoError(t, err)
	port, err := strconv.Atoi(portStr)
	require.NoError(t, err)
	cfg := config.RegistrarConfig{Host: host, Port: port, Username: "u", Password: "p", Extensions: cfgExts}
	a, err := epp.NewGenericEPPAdapter("test", cfg, epp.WithTLSConfig(tlsCfg))
	require.NoError(t, err)
	t.Cleanup(func() { _ = a.Close() })

	srv.InjectPoll(greeting)
	srv.Expect <- loginOKXML
	require.NoError(t, a.Login(context.Background()))
	select {
	case f := <-srv.Received:
		require.Equal(t, "login", command.Parse(f).Name)
		return a, srv, string(f)
	case <-time.After(2 * time.Second):
		t.Fatal("no login frame")
		return nil, nil, ""
	}
}

func TestLoginExtensions_OptIn(t *testing.T) {
	both := greetingWith(registrar.SecDNSNS, registrar.RGPNS)

	t.Run("empty config declares nothing", func(t *testing.T) {
		_, _, login := newExtAdapter(t, nil, both)
		assert.NotContains(t, login, "svcExtension")
		assert.NotContains(t, login, registrar.SecDNSNS)
	})
	t.Run("only listed extension is declared", func(t *testing.T) {
		_, _, login := newExtAdapter(t, []string{registrar.SecDNSNS}, both)
		assert.Contains(t, login, "svcExtension")
		assert.Contains(t, login, registrar.SecDNSNS)
		assert.NotContains(t, login, registrar.RGPNS)
	})
	t.Run("listed but not advertised is not declared", func(t *testing.T) {
		_, _, login := newExtAdapter(t, []string{registrar.RGPNS}, greetingWith(registrar.SecDNSNS))
		assert.NotContains(t, login, "svcExtension")
		assert.NotContains(t, login, registrar.RGPNS)
	})
}

// Byte-identity: with the new features unused, frames carry no extension.
// TestV13Compat has no entry for this phase because no server Config field was
// added (the new behaviour is client-side and opt-in only).
func TestV13FramesUnchangedWhenUnused(t *testing.T) {
	a, srv, _ := newExtAdapter(t, nil, greetingXML)
	ctx := context.Background()

	srv.Expect <- successXML
	_, err := a.CreateDomain(ctx, registrar.DomainCreateRequest{Name: "example.com", Registrant: "JDOE-1", AuthInfo: "secret123", Period: 1})
	require.NoError(t, err)
	create := string(commandFrame(t, srv.Received))

	srv.Expect <- successXML
	_, err = a.UpdateDomain(ctx, registrar.DomainUpdateRequest{Name: "example.com", AddNameservers: []string{"ns3.example.com"}})
	require.NoError(t, err)
	update := string(commandFrame(t, srv.Received))

	srv.Expect <- domainInfoResponseXML
	_, err = a.InfoDomain(ctx, "example.com")
	require.NoError(t, err)
	info := string(commandFrame(t, srv.Received))

	// Goldens recorded from the unmodified (v1.3) code path.
	assert.Equal(t, `<epp:epp xmlns:epp="urn:ietf:params:xml:ns:epp-1.0"><epp:command><epp:create><domain:create xmlns:domain="urn:ietf:params:xml:ns:domain-1.0"><domain:name>example.com</domain:name><domain:period unit="y">1</domain:period><domain:registrant>JDOE-1</domain:registrant><domain:authInfo><domain:pw>secret123</domain:pw></domain:authInfo></domain:create></epp:create><epp:clTRID>gsd-test-2</epp:clTRID></epp:command></epp:epp>`, create)
	assert.Equal(t, `<epp:epp xmlns:epp="urn:ietf:params:xml:ns:epp-1.0"><epp:command><epp:update><domain:update xmlns:domain="urn:ietf:params:xml:ns:domain-1.0"><domain:name>example.com</domain:name><domain:add><domain:ns><domain:hostObj>ns3.example.com</domain:hostObj></domain:ns></domain:add></domain:update></epp:update><epp:clTRID>gsd-test-3</epp:clTRID></epp:command></epp:epp>`, update)
	assert.Equal(t, `<epp:epp xmlns:epp="urn:ietf:params:xml:ns:epp-1.0"><epp:command><epp:info><domain:info xmlns:domain="urn:ietf:params:xml:ns:domain-1.0"><domain:name>example.com</domain:name></domain:info></epp:info><epp:clTRID>gsd-test-4</epp:clTRID></epp:command></epp:epp>`, info)
}
