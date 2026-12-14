//go:build unit

package proxy

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/binary"
	"encoding/pem"
	"io"
	"log"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/pkg/config"
	"github.com/riftcell/epp-test/pkg/epp/frame"
	"github.com/riftcell/epp-test/pkg/epp/record"
	epp_mock "github.com/riftcell/epp-test/pkg/mock/epp"
	"github.com/riftcell/epp-test/pkg/registrar"
	epp "github.com/riftcell/epp-test/pkg/registrar/epp"
)

const (
	canaryPW   = "CANARY-PROXY-PW-6f2e"
	canaryAuth = "CANARY-PROXY-AUTH-0c4d"
)

type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuf) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// selfSignedListener returns a TLS listener on 127.0.0.1:0 with a fresh self-signed cert, its pool and PEM.
func selfSignedListener(t *testing.T) (net.Listener, *x509.CertPool, []byte) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "proxy test"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}, BasicConstraintsValid: true, IsCA: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	require.NoError(t, err)
	cert := tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
	crt, err := x509.ParseCertificate(der)
	require.NoError(t, err)
	pool := x509.NewCertPool()
	pool.AddCert(crt)
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12})
	require.NoError(t, err)
	return ln, pool, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}

type simFiles struct{ cert, key, ca string }

func writeSimFiles(t *testing.T, sim *epp_mock.SimServer) simFiles {
	t.Helper()
	cc, err := epp_mock.GenerateClientCert(sim.CAKey, sim.CACert)
	require.NoError(t, err)
	kd, err := x509.MarshalECPrivateKey(cc.PrivateKey.(*ecdsa.PrivateKey))
	require.NoError(t, err)
	dir := t.TempDir()
	f := simFiles{filepath.Join(dir, "c.pem"), filepath.Join(dir, "k.pem"), filepath.Join(dir, "ca.pem")}
	require.NoError(t, os.WriteFile(f.cert, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cc.Certificate[0]}), 0o600))
	require.NoError(t, os.WriteFile(f.key, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: kd}), 0o600))
	require.NoError(t, os.WriteFile(f.ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: sim.CACert.Raw}), 0o600))
	return f
}

type harness struct {
	p    *Proxy
	addr string
	pool *x509.CertPool
	out  *bytes.Buffer
	w    *record.Writer
	done chan error
}

func startProxy(t *testing.T, upstream string, upTLS *tls.Config, idle time.Duration) *harness {
	t.Helper()
	out := &bytes.Buffer{}
	w, err := record.NewWriter(out, record.Options{Level: record.LevelStrict, Source: record.SourceProxy})
	require.NoError(t, err)
	p, err := New(Config{Upstream: upstream, UpstreamTLS: upTLS, Recorder: w, IdleTimeout: idle})
	require.NoError(t, err)
	ln, pool, _ := selfSignedListener(t)
	ctx, cancel := context.WithCancel(context.Background())
	h := &harness{p: p, addr: ln.Addr().String(), pool: pool, out: out, w: w, done: make(chan error, 1)}
	go func() { h.done <- p.Serve(ctx, ln) }()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-h.done:
			assert.NoError(t, err)
		case <-time.After(5 * time.Second):
			t.Error("Serve did not return")
		}
	})
	return h
}

func adapterFor(t *testing.T, addr string, pool *x509.CertPool, cc *tls.Certificate) *epp.GenericEPPAdapter {
	t.Helper()
	cfg := &tls.Config{RootCAs: pool, ServerName: "127.0.0.1", MinVersion: tls.VersionTLS12}
	if cc != nil {
		cfg.Certificates = []tls.Certificate{*cc}
	}
	host, ps, err := net.SplitHostPort(addr)
	require.NoError(t, err)
	port, err := strconv.Atoi(ps)
	require.NoError(t, err)
	a, err := epp.NewGenericEPPAdapter("proxy", config.RegistrarConfig{Host: host, Port: port, Username: "reg1", Password: canaryPW}, epp.WithTLSConfig(cfg))
	require.NoError(t, err)
	t.Cleanup(func() { _ = a.Close() })
	return a
}

type flowResult struct {
	contact registrar.ContactResult
	domain  registrar.DomainResult
}

func runFlow(t *testing.T, a *epp.GenericEPPAdapter) flowResult {
	t.Helper()
	ctx := context.Background()
	require.NoError(t, a.Login(ctx))
	_, err := a.CreateContact(ctx, registrar.ContactCreateRequest{
		ID: "px-c1", Name: "Canary Proxy", Org: "Canary Proxy GmbH", Email: "canary.proxy@leak.test",
		Street: []string{"1 Canary Way"}, City: "Berlin", CountryCode: "DE", Phone: "+49.5550002222", AuthInfo: "CANARY-PROXY-CA-1a2b",
	})
	require.NoError(t, err)
	c, err := a.InfoContact(ctx, "px-c1")
	require.NoError(t, err)
	_, err = a.CreateDomain(ctx, registrar.DomainCreateRequest{Name: "canary-proxy.example", Registrant: "px-c1", AuthInfo: canaryAuth, Period: 1})
	require.NoError(t, err)
	d, err := a.InfoDomain(ctx, "canary-proxy.example")
	require.NoError(t, err)
	require.NoError(t, a.Logout(ctx))
	return flowResult{c, d}
}

func TestProxyEndToEndCanary(t *testing.T) {
	logs := &syncBuf{}
	log.SetOutput(logs)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })

	sim := epp_mock.NewSimServer(t)
	f := writeSimFiles(t, sim)
	upTLS, err := BuildUpstreamTLS("127.0.0.1", f.cert, f.key, f.ca)
	require.NoError(t, err)
	h := startProxy(t, sim.Addr(), upTLS, 0)
	got := runFlow(t, adapterFor(t, h.addr, h.pool, nil))

	direct := epp_mock.NewSimServer(t)
	cc, err := epp_mock.GenerateClientCert(direct.CAKey, direct.CACert)
	require.NoError(t, err)
	want := runFlow(t, adapterFor(t, direct.Addr(), direct.ClientPool, &cc))

	assert.Equal(t, want.contact.ID, got.contact.ID)
	assert.Equal(t, want.contact.Name, got.contact.Name)
	assert.Equal(t, want.contact.Email, got.contact.Email)
	assert.Equal(t, want.domain.Name, got.domain.Name)
	assert.Equal(t, want.domain.Registrant, got.domain.Registrant)
	assert.Equal(t, want.domain.Status, got.domain.Status)

	require.Eventually(t, func() bool { return h.w.Stats().Recorded >= 4 }, 3*time.Second, 10*time.Millisecond)
	require.NoError(t, h.w.Finish())
	rec, err := record.Parse("proxy", h.out.Bytes())
	require.NoError(t, err)
	assert.Equal(t, record.SourceProxy, rec.Source)
	assert.NotEmpty(t, rec.ExtURIs)
	for _, ex := range rec.Exchanges {
		assert.NotEqual(t, "login", ex.Command)
	}
	assert.EqualValues(t, 1, h.p.Stats().LoginPassthrough)
	all := h.out.String() + logs.String()
	for _, c := range []string{canaryPW, canaryAuth, "canary.proxy@leak.test", "5550002222", "Canary Proxy", "CANARY-PROXY-CA"} {
		assert.NotContains(t, all, c)
	}
	assert.Contains(t, logs.String(), "proxy: login passthrough")
	assert.NotContains(t, logs.String(), "<epp")
}

func TestProxyUntrustedUpstream(t *testing.T) {
	sim := epp_mock.NewSimServer(t)
	upTLS, err := BuildUpstreamTLS("127.0.0.1", "", "", "") // system roots: sim CA untrusted
	require.NoError(t, err)
	h := startProxy(t, sim.Addr(), upTLS, 0)
	a := adapterFor(t, h.addr, h.pool, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	require.Error(t, a.Login(ctx))
	require.NoError(t, h.w.Finish())
	rec, err := record.Parse("p", h.out.Bytes())
	require.NoError(t, err)
	assert.Empty(t, rec.Exchanges)
}

func rawClient(t *testing.T, h *harness) *tls.Conn {
	t.Helper()
	c, err := tls.Dial("tcp", h.addr, &tls.Config{RootCAs: h.pool, ServerName: "127.0.0.1", MinVersion: tls.VersionTLS12})
	require.NoError(t, err)
	t.Cleanup(func() { _ = c.Close() })
	require.NoError(t, c.SetDeadline(time.Now().Add(5*time.Second)))
	return c
}

func TestProxyUnclassifiableFrameNotRecorded(t *testing.T) {
	sim := epp_mock.NewSimServer(t)
	f := writeSimFiles(t, sim)
	upTLS, err := BuildUpstreamTLS("127.0.0.1", f.cert, f.key, f.ca)
	require.NoError(t, err)
	h := startProxy(t, sim.Addr(), upTLS, 0)
	c := rawClient(t, h)
	_, err = frame.ReadFrameLimit(c, frame.DefaultMaxFrame)
	require.NoError(t, err)
	require.NoError(t, frame.WriteFrame(c, []byte("<<not xml")))
	resp, err := frame.ReadFrameLimit(c, frame.DefaultMaxFrame)
	require.NoError(t, err)
	assert.NotEmpty(t, resp)
	require.Eventually(t, func() bool { return h.p.Stats().Unrecorded == 1 }, 3*time.Second, 10*time.Millisecond)
	assert.EqualValues(t, 0, h.p.Stats().Relayed)
}

func TestProxyUpstreamClosesMidSession(t *testing.T) {
	uln, upool, upem := selfSignedListener(t)
	go func() {
		c, err := uln.Accept()
		if err != nil {
			return
		}
		_ = frame.WriteFrame(c, []byte(`<epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><greeting/></epp>`))
		_, _ = frame.ReadFrameLimit(c, frame.DefaultMaxFrame)
		_ = c.Close()
	}()
	t.Cleanup(func() { _ = uln.Close() })
	_ = upool
	ca := filepath.Join(t.TempDir(), "ca.pem")
	require.NoError(t, os.WriteFile(ca, upem, 0o600))
	upTLS, err := BuildUpstreamTLS("127.0.0.1", "", "", ca)
	require.NoError(t, err)
	h := startProxy(t, uln.Addr().String(), upTLS, 0)
	c := rawClient(t, h)
	_, err = frame.ReadFrameLimit(c, frame.DefaultMaxFrame)
	require.NoError(t, err)
	require.NoError(t, frame.WriteFrame(c, []byte(`<epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><hello/></epp>`)))
	_, err = frame.ReadFrameLimit(c, frame.DefaultMaxFrame)
	require.Error(t, err)
}

func TestProxyTruncatedFrameCutByIdleDeadline(t *testing.T) {
	sim := epp_mock.NewSimServer(t)
	f := writeSimFiles(t, sim)
	upTLS, err := BuildUpstreamTLS("127.0.0.1", f.cert, f.key, f.ca)
	require.NoError(t, err)
	h := startProxy(t, sim.Addr(), upTLS, 200*time.Millisecond)
	c := rawClient(t, h)
	_, err = frame.ReadFrameLimit(c, frame.DefaultMaxFrame)
	require.NoError(t, err)
	var hdr [4]byte
	binary.BigEndian.PutUint32(hdr[:], 104)
	_, err = c.Write(append(hdr[:], []byte("<ep")...))
	require.NoError(t, err)
	start := time.Now()
	_, err = io.ReadAll(c)
	_ = err
	assert.Less(t, time.Since(start), 3*time.Second)
}

func TestNewValidation(t *testing.T) {
	w, err := record.NewWriter(&bytes.Buffer{}, record.Options{Level: record.LevelStrict, Source: record.SourceProxy})
	require.NoError(t, err)
	tc := &tls.Config{MinVersion: tls.VersionTLS12}
	_, err = New(Config{Upstream: "h:700", UpstreamTLS: tc})
	assert.Error(t, err)
	_, err = New(Config{Recorder: w, UpstreamTLS: tc})
	assert.Error(t, err)
	_, err = New(Config{Upstream: "h:700", Recorder: w})
	assert.Error(t, err)
	_, err = New(Config{Upstream: "h:700", Recorder: w, UpstreamTLS: tc})
	assert.NoError(t, err)
}

func TestProxySourceHasNoInsecureTLS(t *testing.T) {
	ents, err := os.ReadDir(".")
	require.NoError(t, err)
	for _, e := range ents {
		n := e.Name()
		if !strings.HasSuffix(n, ".go") || strings.HasSuffix(n, "_test.go") {
			continue
		}
		b, err := os.ReadFile(n)
		require.NoError(t, err)
		for _, bad := range []string{"InsecureSkipVerify", "KeyLogWriter", "VerifyPeerCertificate"} {
			assert.NotContains(t, string(b), bad, n)
		}
	}
}
