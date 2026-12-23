//go:build unit

package eppsim

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/internal/healthprobe"
	"github.com/riftcell/epp-test/pkg/epp/frame"
	"github.com/riftcell/epp-test/pkg/fault"
)

func statelessCfg(p fault.FaultProfile, t *testing.T) Config {
	t.Helper()
	require.NoError(t, p.ParseDurations())
	return Config{Mode: ModeStateless, Profile: p}
}

func TestSetFaultProfileAffectsOnlyNewConnections(t *testing.T) {
	s := New(statelessCfg(fault.FaultProfile{ResponseDelay: "1ms"}, t))
	addr := startServer(t, s)
	old := dialServer(t, addr)

	require.NoError(t, s.SetFaultProfile(fault.FaultProfile{LoginMode: "always"}))
	assert.Contains(t, roundTrip(t, old, loginAs("u", "p", "A-1")), `code="1000"`)

	fresh := dialServer(t, addr)
	assert.Contains(t, roundTrip(t, fresh, loginAs("u", "p", "A-2")), `code="2200"`)

	s.ClearFaultProfile()
	cleared := dialServer(t, addr)
	assert.Contains(t, roundTrip(t, cleared, loginAs("u", "p", "A-3")), `code="1000"`)
}

func TestSetFaultProfileInvalidKeepsStored(t *testing.T) {
	s := New(statelessCfg(fault.FaultProfile{ResponseDelay: "50ms-500ms"}, t))
	require.Error(t, s.SetFaultProfile(fault.FaultProfile{LoginMode: "bogus"}))
	assert.Equal(t, "50ms-500ms", s.FaultProfile().ResponseDelay)
	require.NoError(t, s.SetFaultProfile(fault.FaultProfile{ResponseDelay: "1ms-2ms"}))
	assert.Equal(t, "1ms-2ms", s.FaultProfile().ResponseDelay)
}

func TestResetKeepsFaultProfile(t *testing.T) {
	s := New(statelessCfg(fault.FaultProfile{LoginMode: "always"}, t))
	s.Reset()
	assert.Equal(t, "always", s.FaultProfile().LoginMode)
}

func TestFaultSeedDeterministicPerConnection(t *testing.T) {
	draw := func() map[uint64]time.Duration {
		cfg := statelessCfg(fault.FaultProfile{LoginDelay: "1ms-1000ms"}, t)
		cfg.RandSeed = 42
		s := New(cfg)
		var mu sync.Mutex
		got := map[uint64]time.Duration{}
		s.engineHook = func(seq uint64, e *fault.FaultEngine) {
			mu.Lock()
			got[seq] = e.LoginDelay()
			mu.Unlock()
		}
		addr := startServer(t, s)
		for i := 0; i < 3; i++ {
			dialServer(t, addr)
		}
		mu.Lock()
		defer mu.Unlock()
		out := map[uint64]time.Duration{}
		for k, v := range got {
			out[k] = v
		}
		return out
	}
	a, b := draw(), draw()
	require.Len(t, a, 3)
	assert.Equal(t, a, b)
}

func selfSignedTLS(t *testing.T) *tls.Config {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	tpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "localhost"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		DNSNames: []string{"localhost"},
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	require.NoError(t, err)
	return &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}, MinVersion: tls.VersionTLS12}
}

func TestTLSProbeIsQuietUndelayedAndUncounted(t *testing.T) {
	s := New(statelessCfg(fault.FaultProfile{ConnectDelay: "2s"}, t))
	tcp, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	ln := tls.NewListener(tcp, selfSignedTLS(t))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- s.Serve(ctx, ln) }()
	t.Cleanup(func() { cancel(); <-done })

	start := time.Now()
	c, err := tls.Dial("tcp", tcp.Addr().String(), &tls.Config{ServerName: healthprobe.ProbeServerName, InsecureSkipVerify: true}) //nolint:gosec // test
	require.NoError(t, err)
	assert.Less(t, time.Since(start), 500*time.Millisecond)
	require.NoError(t, c.SetReadDeadline(time.Now().Add(2*time.Second)))
	_, err = frame.ReadFrame(c)
	require.Error(t, err, "probe must receive no greeting")
	_ = c.Close() //nolint:errcheck // test teardown

	assert.Contains(t, string(s.Metrics()), "epp_mock_connections_total 0")
	assert.Equal(t, uint64(0), s.faultSeq.Load())
}

func TestEagerHandshakeCountsNormalClient(t *testing.T) {
	s := New(statelessCfg(fault.FaultProfile{}, t))
	tcp, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	ln := tls.NewListener(tcp, selfSignedTLS(t))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- s.Serve(ctx, ln) }()
	t.Cleanup(func() { cancel(); <-done })

	c, err := tls.Dial("tcp", tcp.Addr().String(), &tls.Config{ServerName: "localhost", InsecureSkipVerify: true}) //nolint:gosec // test
	require.NoError(t, err)
	t.Cleanup(func() { _ = c.Close() }) //nolint:errcheck // test teardown
	require.NoError(t, c.SetReadDeadline(time.Now().Add(2*time.Second)))
	g, err := frame.ReadFrame(c)
	require.NoError(t, err)
	assert.True(t, strings.Contains(string(g), "greeting"))
	assert.Contains(t, string(s.Metrics()), "epp_mock_connections_total 1")
}
