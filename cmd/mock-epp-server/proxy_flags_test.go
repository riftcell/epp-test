//go:build unit

package main

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"log"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/pkg/config"
	"github.com/riftcell/epp-test/pkg/epp/record"
	epp_mock "github.com/riftcell/epp-test/pkg/mock/epp"
	epp "github.com/riftcell/epp-test/pkg/registrar/epp"
)

func okProxy() proxyFlags {
	return proxyFlags{Upstream: "registry.example:700", Record: "out.yaml", Addr: "127.0.0.1:7700", Profile: "generic", Mode: "stateful"}
}

func TestValidateProxy(t *testing.T) {
	assert.NoError(t, validateProxy(proxyFlags{Fixtures: "x", Addr: "0.0.0.0:1"}), "simulator mode untouched")
	assert.NoError(t, validateProxy(okProxy()))

	f := okProxy()
	f.Record = ""
	assert.ErrorContains(t, validateProxy(f), "--upstream needs --record")

	f = okProxy()
	f.Upstream = "tls://x:700"
	assert.Error(t, validateProxy(f))

	f = okProxy()
	f.Addr = "0.0.0.0:7700"
	assert.ErrorContains(t, validateProxy(f), "loopback")
	f.AllowNonLoopback = true
	assert.NoError(t, validateProxy(f))

	f = okProxy()
	f.Cert = "c.pem"
	assert.Error(t, validateProxy(f))
	f.Key = "k.pem"
	assert.NoError(t, validateProxy(f))

	f = okProxy()
	f.Fixtures, f.Replay, f.Seed, f.Profile, f.FaultProfile, f.AdminAddr, f.Mode = "a", "b", "c", "internetx", "d", "e", "stateless"
	f.ReplayStrict, f.FaultFlagsSet = true, true
	err := validateProxy(f)
	require.Error(t, err)
	for _, n := range []string{"--fixtures", "--replay ", "--replay-strict", "--seed", "--profile", "--fault-profile", "fault flags", "--admin-addr", "--mode stateless"} {
		assert.Contains(t, err.Error(), n)
	}
}

func TestProxyBannerNoPaths(t *testing.T) {
	b := proxyBanner("r.example:700", true, true)
	assert.Equal(t, "proxy upstream=r.example:700 (verified TLS, client-cert=set, ca=custom)", b)
	assert.Equal(t, "proxy upstream=r.example:700 (verified TLS, client-cert=none, ca=system)", proxyBanner("r.example:700", false, false))
}

func TestProxyEnvPrecedence(t *testing.T) {
	t.Setenv(envUpstream, "env.example:700")
	t.Setenv(envUpstreamCert, "env-cert")
	t.Setenv(envAllowNonLoopback, "true")
	assert.Equal(t, "env.example:700", envString(envUpstream, ""))
	assert.Equal(t, "env-cert", envString(envUpstreamCert, ""))
	assert.Equal(t, "", envString(envUpstreamKey, ""))
	b, err := envBool(envAllowNonLoopback, false)
	require.NoError(t, err)
	assert.True(t, b)
}

func TestRunProxyWiring(t *testing.T) {
	var logs bytes.Buffer
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })

	sim := epp_mock.NewSimServer(t)
	cc, err := epp_mock.GenerateClientCert(sim.CAKey, sim.CACert)
	require.NoError(t, err)
	kd, err := x509.MarshalECPrivateKey(cc.PrivateKey.(*ecdsa.PrivateKey))
	require.NoError(t, err)
	dir := t.TempDir()
	certF, keyF, caF := filepath.Join(dir, "c.pem"), filepath.Join(dir, "k.pem"), filepath.Join(dir, "ca.pem")
	require.NoError(t, os.WriteFile(certF, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cc.Certificate[0]}), 0o600))
	require.NoError(t, os.WriteFile(keyF, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: kd}), 0o600))
	require.NoError(t, os.WriteFile(caF, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: sim.CACert.Raw}), 0o600))

	mock, err := genSelfSignedCert(nil)
	require.NoError(t, err)
	leaf, err := x509.ParseCertificate(mock.Certificate[0])
	require.NoError(t, err)
	pool := x509.NewCertPool()
	pool.AddCert(leaf)
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{mock}, MinVersion: tls.VersionTLS12})
	require.NoError(t, err)

	out := &bytes.Buffer{}
	w, err := record.NewWriter(out, record.Options{Level: record.LevelStrict, Source: record.SourceProxy})
	require.NoError(t, err)

	pf := proxyFlags{Upstream: sim.Addr(), Cert: certF, Key: keyF, CA: caF}
	ctx, cancel := context.WithCancel(context.Background())
	type res struct {
		err error
	}
	done := make(chan res, 1)
	go func() {
		_, err := runProxy(ctx, ln, pf, w, 0, 0)
		done <- res{err}
	}()

	host, ps, err := net.SplitHostPort(ln.Addr().String())
	require.NoError(t, err)
	port, err := strconv.Atoi(ps)
	require.NoError(t, err)
	a, err := epp.NewGenericEPPAdapter("p", config.RegistrarConfig{Host: host, Port: port, Username: "reg1", Password: "pw-secret-1"},
		epp.WithTLSConfig(&tls.Config{RootCAs: pool, ServerName: "127.0.0.1", MinVersion: tls.VersionTLS12}))
	require.NoError(t, err)
	require.NoError(t, a.Login(context.Background()))
	_, err = a.InfoDomain(context.Background(), "wired.example")
	_ = err // the domain does not exist; the exchange is still recorded
	require.Eventually(t, func() bool { return w.Stats().Recorded >= 1 }, 3*time.Second, 10*time.Millisecond)
	_ = a.Close()
	cancel()
	select {
	case r := <-done:
		require.NoError(t, r.err)
	case <-time.After(5 * time.Second):
		t.Fatal("runProxy did not return")
	}
	require.NoError(t, w.Finish())
	rec, err := record.Parse("p", out.Bytes())
	require.NoError(t, err)
	assert.Len(t, rec.Exchanges, 1)
	for _, p := range []string{certF, keyF, caF, "pw-secret-1"} {
		assert.False(t, strings.Contains(logs.String(), p), "log leaks %s", p)
	}
}

func TestValidateProxySimFlags(t *testing.T) {
	f := okProxy()
	f.SimFlagsSet = []string{"state-scope", "clock"}
	err := validateProxy(f)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "--state-scope")
	assert.Contains(t, err.Error(), "--clock")

	f.SimFlagsSet = nil
	assert.NoError(t, validateProxy(f))
}

func TestSimFlagsSet(t *testing.T) {
	got := simFlagsSet(map[string]bool{"clock": true, "state-scope": true, "san": true, "addr": true, "record": true})
	assert.Equal(t, []string{"state-scope", "clock"}, got)
	assert.Empty(t, simFlagsSet(map[string]bool{"san": true}))
}

func TestProxyEnvWarnings(t *testing.T) {
	env := map[string]string{"EPP_MOCK_STATE_SCOPE": "registrar", "EPP_MOCK_ADMIN_TOKEN": "x"}
	getenv := func(k string) string { return env[k] }
	w := proxyEnvWarnings(getenv, nil)
	require.Len(t, w, 2)
	assert.Contains(t, strings.Join(w, "\n"), "EPP_MOCK_STATE_SCOPE")
	assert.Len(t, proxyEnvWarnings(getenv, map[string]bool{"state-scope": true}), 1)

	env = map[string]string{"EPP_MOCK_SAN": "a", "EPP_MOCK_ADDR": "b", "EPP_MOCK_RECORD": "c", "EPP_MOCK_REDACT": "d",
		"EPP_MOCK_UPSTREAM": "e", "EPP_MOCK_MAX_FRAME": "1", "EPP_MOCK_IDLE_TIMEOUT": "1s"}
	assert.Empty(t, proxyEnvWarnings(getenv, nil))
}
