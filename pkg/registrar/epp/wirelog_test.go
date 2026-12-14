//go:build unit

package epp_test

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"net"
	"os/exec"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/pkg/config"
	"github.com/riftcell/epp-test/pkg/epp/record"
	epp_mock "github.com/riftcell/epp-test/pkg/mock/epp"
	"github.com/riftcell/epp-test/pkg/registrar"
	epp "github.com/riftcell/epp-test/pkg/registrar/epp"
)

func wireFixture(t *testing.T, opts ...epp.Option) *epp.GenericEPPAdapter {
	t.Helper()
	sim := epp_mock.NewSimServer(t, epp_mock.WithProfile("internetx"))
	clientCert, err := epp_mock.GenerateClientCert(sim.CAKey, sim.CACert)
	require.NoError(t, err)
	tlsCfg := &tls.Config{Certificates: []tls.Certificate{clientCert}, RootCAs: sim.ClientPool, ServerName: "127.0.0.1"}
	host, portStr, err := net.SplitHostPort(sim.Addr())
	require.NoError(t, err)
	port, err := strconv.Atoi(portStr)
	require.NoError(t, err)
	cfg := config.RegistrarConfig{Host: host, Port: port, Username: "reg1", Password: "CANARY-PW-3c9d"}
	opts = append([]epp.Option{epp.WithTLSConfig(tlsCfg)}, opts...)
	a, err := epp.NewGenericEPPAdapter("internetx", cfg, opts...)
	require.NoError(t, err)
	t.Cleanup(func() { _ = a.Close() })
	return a
}

type failWriter struct{}

func (failWriter) Write([]byte) (int, error) { return 0, errors.New("disk full") }

func TestWireLog_CanaryTap(t *testing.T) {
	var buf bytes.Buffer
	a := wireFixture(t, epp.WithWireLog(&buf, record.LevelStrict))
	ctx := context.Background()
	require.NoError(t, a.Login(ctx))
	_, err := a.CreateContact(ctx, registrar.ContactCreateRequest{
		ID: "tap-c1", Name: "Canary Tapper", Org: "Canary Tap GmbH", Email: "canary.tap@leak.test",
		Street: []string{"1 Canary Way"}, City: "Berlin", CountryCode: "DE", Phone: "+49.5550001111", AuthInfo: "CANARY-AUTH-4e7f",
	})
	require.NoError(t, err)
	_, err = a.InfoContact(ctx, "tap-c1")
	require.NoError(t, err)
	_, err = a.CreateDomain(ctx, registrar.DomainCreateRequest{
		Name: "canary-tap.example", Registrant: "tap-c1", AuthInfo: "CANARY-DOM-8a1b", Period: 1,
	})
	require.NoError(t, err)
	_, err = a.InfoDomain(ctx, "canary-tap.example")
	require.NoError(t, err)
	require.NoError(t, a.Logout(ctx))
	require.NoError(t, a.FinishWireLog())

	rec, err := record.Parse("tap", buf.Bytes())
	require.NoError(t, err)
	assert.Equal(t, record.SourceAdapterTap, rec.Source)
	assert.GreaterOrEqual(t, len(rec.Exchanges), 4)
	for _, ex := range rec.Exchanges {
		assert.NotEqual(t, "login", ex.Command)
		assert.NotEqual(t, "logout", ex.Command)
	}
	out := buf.String()
	for _, c := range []string{"CANARY-PW", "canary.tap@leak.test", "5550001111", "Canary Tapper", "Canary Tap GmbH", "CANARY-AUTH", "CANARY-DOM"} {
		assert.NotContains(t, out, c)
	}
	assert.NotEmpty(t, rec.ExtURIs, "greeting ext URIs recorded in header")
}

func TestWireLog_FailingWriterNeverFailsOps(t *testing.T) {
	a := wireFixture(t, epp.WithWireLog(failWriter{}, record.LevelStrict))
	ctx := context.Background()
	require.NoError(t, a.Login(ctx))
	for i := 0; i < 3; i++ {
		_, err := a.CheckDomain(ctx, "free-name.example")
		require.NoError(t, err)
	}
	require.NoError(t, a.Logout(ctx))
}

func TestWireLog_InvalidLevel(t *testing.T) {
	_, err := epp.NewGenericEPPAdapter("x", config.RegistrarConfig{}, epp.WithWireLog(&bytes.Buffer{}, record.Level("bogus")))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "wire log")
}

func TestWireLog_FinishEmpty(t *testing.T) {
	var buf bytes.Buffer
	a := wireFixture(t, epp.WithWireLog(&buf, record.LevelStrict))
	require.NoError(t, a.FinishWireLog())
	rec, err := record.Parse("empty", buf.Bytes())
	require.NoError(t, err)
	assert.Empty(t, rec.Exchanges)
}

func TestWireLog_ImportGraph(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go binary not on PATH")
	}
	out, err := exec.Command("go", "list", "-deps", ".").Output()
	require.NoError(t, err)
	const base = "github.com/riftcell/epp-test/internal/eppsim"
	for _, l := range strings.Fields(string(out)) {
		if l == base || strings.HasPrefix(l, base+"/") {
			assert.Equal(t, base+"/command", l)
		}
	}
}
