//go:build unit

package healthprobe_test

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/internal/eppsim"
	"github.com/riftcell/epp-test/internal/healthprobe"
	"github.com/riftcell/epp-test/pkg/fault"
)

func tlsConf(t *testing.T) *tls.Config {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	tpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "localhost"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	require.NoError(t, err)
	return &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}, MinVersion: tls.VersionTLS12}
}

func startEPP(t *testing.T, p fault.FaultProfile) (string, *eppsim.Server) {
	t.Helper()
	require.NoError(t, p.ParseDurations())
	s := eppsim.New(eppsim.Config{Mode: eppsim.ModeStateless, Profile: p})
	tcp, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- s.Serve(ctx, tls.NewListener(tcp, tlsConf(t))) }()
	t.Cleanup(func() { cancel(); <-done })
	return tcp.Addr().String(), s
}

func plainListener(t *testing.T, hold bool) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	var conns []net.Conn
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			if hold {
				conns = append(conns, c)
			} else {
				_ = c.Close() //nolint:errcheck // test
			}
		}
	}()
	t.Cleanup(func() {
		_ = ln.Close() //nolint:errcheck // test
		<-done
		for _, c := range conns {
			_ = c.Close() //nolint:errcheck // test
		}
	})
	return ln.Addr().String()
}

func closedAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	a := ln.Addr().String()
	require.NoError(t, ln.Close())
	return a
}

func run(env map[string]string, args ...string) (int, string) {
	var out, errb bytes.Buffer
	code := healthprobe.Run(args, &out, &errb, func(k string) string { return env[k] })
	return code, errb.String()
}

func TestProbeEPPIgnoresConnectDelayAndIsUncounted(t *testing.T) {
	addr, s := startEPP(t, fault.FaultProfile{ConnectDelay: "3s"})
	start := time.Now()
	require.NoError(t, healthprobe.ProbeEPP(context.Background(), addr, 3*time.Second))
	assert.Less(t, time.Since(start), time.Second)
	assert.Contains(t, string(s.Metrics()), "epp_mock_connections_total 0")
}

func TestProbeRRI(t *testing.T) {
	require.NoError(t, healthprobe.ProbeRRI(context.Background(), plainListener(t, false), time.Second))
	require.Error(t, healthprobe.ProbeRRI(context.Background(), closedAddr(t), time.Second))
}

func TestAutoDetection(t *testing.T) {
	epp, _ := startEPP(t, fault.FaultProfile{})
	rri := plainListener(t, false)
	dead := closedAddr(t)

	code, _ := run(map[string]string{"EPP_MOCK_ADDR": epp, "RRI_MOCK_ADDR": dead})
	assert.Equal(t, 0, code, "only EPP listening")
	code, _ = run(map[string]string{"EPP_MOCK_ADDR": dead, "RRI_MOCK_ADDR": rri})
	assert.Equal(t, 0, code, "only RRI listening")

	code, msg := run(map[string]string{"EPP_MOCK_ADDR": dead, "RRI_MOCK_ADDR": closedAddr(t)})
	assert.Equal(t, 1, code)
	assert.Contains(t, msg, dead)

	// A plain TCP listener on the EPP port fails the TLS handshake; RRI closed.
	code, _ = run(map[string]string{"EPP_MOCK_ADDR": plainListener(t, false), "RRI_MOCK_ADDR": dead})
	assert.Equal(t, 1, code)

	code, _ = run(nil, "-target", "rri", "-addr", rri)
	assert.Equal(t, 0, code)
	code, _ = run(nil, "-addr", epp)
	assert.Equal(t, 0, code)
}

func TestBlackHoleTimesOut(t *testing.T) {
	hole := plainListener(t, true)
	start := time.Now()
	code, _ := run(nil, "-timeout=100ms", "-target", "epp", "-addr", hole)
	assert.Equal(t, 1, code)
	assert.Less(t, time.Since(start), 500*time.Millisecond)
	start = time.Now()
	code, _ = run(map[string]string{"EPP_MOCK_ADDR": hole, "RRI_MOCK_ADDR": closedAddr(t)}, "-timeout=100ms")
	assert.Equal(t, 1, code)
	assert.Less(t, time.Since(start), 500*time.Millisecond)
}

func TestUsageErrors(t *testing.T) {
	code, _ := run(nil, "-target", "bogus")
	assert.Equal(t, 2, code)
	code, _ = run(nil, "-nope")
	assert.Equal(t, 2, code)
}

func TestWildcardHostDialsLoopback(t *testing.T) {
	_, port, err := net.SplitHostPort(plainListener(t, false))
	require.NoError(t, err)
	code, _ := run(map[string]string{"RRI_MOCK_ADDR": "0.0.0.0:" + port, "EPP_MOCK_ADDR": closedAddr(t)})
	assert.Equal(t, 0, code)
}

// TestAnnouncedAddr covers the address a running server records: the probe prefers it to the env
// vars, falls back when it is absent, and its own -addr still wins.
func TestAnnouncedAddr(t *testing.T) {
	epp, _ := startEPP(t, fault.FaultProfile{})
	rri := plainListener(t, false)
	_, eppPort, err := net.SplitHostPort(epp)
	require.NoError(t, err)
	stale := map[string]string{"EPP_MOCK_ADDR": closedAddr(t), "RRI_MOCK_ADDR": closedAddr(t)}

	t.Run("epp address beats stale env", func(t *testing.T) {
		defer healthprobe.SetAddrDir(t.TempDir())()
		remove, err := healthprobe.Announce("epp", "0.0.0.0:"+eppPort)
		require.NoError(t, err)
		code, msg := run(stale, "-target", "epp")
		assert.Equal(t, 0, code, msg)
		code, msg = run(stale)
		assert.Equal(t, 0, code, msg)

		remove()
		code, _ = run(stale, "-target", "epp")
		assert.Equal(t, 1, code, "removed file must fall back to env")
	})

	t.Run("rri address", func(t *testing.T) {
		defer healthprobe.SetAddrDir(t.TempDir())()
		_, err := healthprobe.Announce("rri", rri)
		require.NoError(t, err)
		code, msg := run(stale)
		assert.Equal(t, 0, code, msg)
	})

	t.Run("re-announce overwrites", func(t *testing.T) {
		defer healthprobe.SetAddrDir(t.TempDir())()
		_, err := healthprobe.Announce("epp", closedAddr(t))
		require.NoError(t, err)
		_, err = healthprobe.Announce("epp", epp)
		require.NoError(t, err)
		code, msg := run(stale, "-target", "epp")
		assert.Equal(t, 0, code, msg)
	})

	t.Run("probe -addr wins", func(t *testing.T) {
		defer healthprobe.SetAddrDir(t.TempDir())()
		_, err := healthprobe.Announce("epp", epp)
		require.NoError(t, err)
		code, _ := run(nil, "-target", "epp", "-addr", closedAddr(t))
		assert.Equal(t, 1, code)
	})

	t.Run("missing dir writes nothing and env is used", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "absent")
		defer healthprobe.SetAddrDir(dir)()
		remove, err := healthprobe.Announce("epp", closedAddr(t))
		require.NoError(t, err)
		remove()
		_, statErr := os.Stat(dir)
		assert.True(t, os.IsNotExist(statErr))
		code, msg := run(map[string]string{"EPP_MOCK_ADDR": epp, "RRI_MOCK_ADDR": closedAddr(t)})
		assert.Equal(t, 0, code, msg)
	})
}
