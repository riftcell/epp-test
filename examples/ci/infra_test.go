//go:build unit

// Package ci_test holds one runnable sample per CI-usability feature of the mock servers: the
// healthcheck, inline seed YAML, verifiable TLS and the stdlib admin client. The snippets in
// docs/how-to-docker-mock.md and docs/how-to-testcontainers.md are copied from the constants in this
// file, and docs_snippets_test.go fails when they drift apart.
package ci_test

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/pem"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	"github.com/riftcell/epp-test/internal/eppsim"
	"github.com/riftcell/epp-test/internal/eppsim/admin"
	"github.com/riftcell/epp-test/internal/eppsim/seed"
	"github.com/riftcell/epp-test/internal/healthprobe"
	"github.com/riftcell/epp-test/pkg/fault"
	adminclient "github.com/riftcell/epp-test/pkg/mock/admin"
)

// healthcheckCmd is the command the image HEALTHCHECK runs; run it yourself with docker exec.
const healthcheckCmd = "/mock-epp-server healthcheck"

// seedYAML is a one-domain seed. EPP_MOCK_SEED_YAML takes it inline, or base64-encoded when the value
// has none of ':', a newline, '{' or a space.
const seedYAML = `contacts:
  - id: con1
    clID: reg-a
    postalInfo:
      - type: int
        name: Max Mustermann
        addr:
          city: Berlin
          cc: DE
    email: max@example.com
domains:
  - name: a.example
    clID: reg-a
    registrant: con1
`

// composeHealthcheckYAML overrides the image health check in Docker Compose; the exec form is needed because
// the image has no shell.
const composeHealthcheckYAML = `services:
  epp:
    image: riftcell/epp-mock:latest
    healthcheck:
      test: ["CMD", "/mock-epp-server", "healthcheck"]
      interval: 2s
      timeout: 3s
      retries: 10
`

// servicesSeedYAML is a GitHub Actions services entry that passes the seed inline as a multi-line env value.
const servicesSeedYAML = `services:
  epp-mock:
    image: riftcell/epp-mock:latest
    ports: ["7700:7700"]
    env:
      EPP_MOCK_SEED_YAML: |
        contacts:
          - id: con1
            clID: reg-a
            postalInfo:
              - type: int
                name: Max Mustermann
                addr:
                  city: Berlin
                  cc: DE
            email: max@example.com
        domains:
          - name: a.example
            clID: reg-a
            registrant: con1
`

// adminFaultsYAML is the body sent with PUT /faults.
const adminFaultsYAML = `login_mode: always
`

// adminClientSnippet is the admin client usage shown in the docs.
const adminClientSnippet = `cl := admin.New("127.0.0.1:7702", "test-token")
if _, err := cl.SetFaults(ctx, []byte(faultsYAML), "application/yaml"); err != nil {
	t.Fatal(err)
}
defer cl.ClearFaults(ctx)
caPEM, err := cl.CA(ctx)`

// newCA returns a generated CA certificate (PEM) and a leaf for localhost signed by it.
func newCA(t *testing.T) ([]byte, tls.Certificate) {
	t.Helper()
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	caTpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "sample CA"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTpl, caTpl, &caKey.PublicKey, caKey)
	require.NoError(t, err)
	caCert, err := x509.ParseCertificate(caDER)
	require.NoError(t, err)

	leafKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	leafTpl := &x509.Certificate{
		SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "localhost"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames: []string{"localhost"},
	}
	leafDER, err := x509.CreateCertificate(rand.Reader, leafTpl, caCert, &leafKey.PublicKey, caKey)
	require.NoError(t, err)
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER}),
		tls.Certificate{Certificate: [][]byte{leafDER}, PrivateKey: leafKey}
}

// startEPP serves srv over TLS (no client certificate required) and returns the address.
func startEPP(t *testing.T, srv *eppsim.Server, cert tls.Certificate) string {
	t.Helper()
	tcp, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	ln := tls.NewListener(tcp, &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- srv.Serve(ctx, ln) }()
	t.Cleanup(func() { cancel(); <-done })
	return tcp.Addr().String()
}

// startAdmin serves the admin API for srv and returns its address.
func startAdmin(t *testing.T, srv *eppsim.Server, token string, caPEM []byte) string {
	t.Helper()
	a, err := admin.Start("127.0.0.1:0", srv, admin.Options{Token: token, CAPEM: caPEM})
	require.NoError(t, err)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = a.Shutdown(ctx) //nolint:errcheck // best-effort close in Cleanup
	})
	return a.Addr()
}

// TestHealthcheckNotDelayed shows INFRA-07: the healthcheck subcommand (the image HEALTHCHECK) completes a
// TLS handshake and returns 0 at once, although every real connection waits 2s (connect_delay).
func TestHealthcheckNotDelayed(t *testing.T) {
	p := fault.FaultProfile{ConnectDelay: "2s"}
	require.NoError(t, p.ParseDurations())
	_, cert := newCA(t)
	addr := startEPP(t, eppsim.New(eppsim.Config{Profile: p}), cert)

	var stderr bytes.Buffer
	start := time.Now()
	code := healthprobe.Run([]string{"-addr", addr, "-timeout", "1s"}, nil, &stderr, func(string) string { return "" })
	assert.Equal(t, 0, code, stderr.String())
	assert.Less(t, time.Since(start), time.Second)

	// Nothing listens here, so the check is unhealthy (exit 1).
	free, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	dead := free.Addr().String()
	require.NoError(t, free.Close())
	code = healthprobe.Run([]string{"-addr", dead, "-timeout", "500ms"}, nil, &stderr, func(string) string { return "" })
	assert.Equal(t, 1, code)
}

// TestSeedYAMLInlineOrBase64 shows INFRA-08: the same seed text works inline and base64-encoded. The server
// treats a value containing ':', a newline, '{' or a space as inline YAML and anything else as base64
// (cmd/mock-epp-server decodeInlineOrBase64); both forms end up in the same parser.
func TestSeedYAMLInlineOrBase64(t *testing.T) {
	encoded := base64.StdEncoding.EncodeToString([]byte(seedYAML))
	assert.NotContains(t, encoded, ":", "a base64 value must not look inline")
	raw, err := base64.StdEncoding.DecodeString(encoded)
	require.NoError(t, err)

	inline, err := seed.Parse("inline", []byte(seedYAML))
	require.NoError(t, err)
	decoded, err := seed.Parse("base64", raw)
	require.NoError(t, err)
	require.Len(t, inline.Domains, 1)
	assert.Equal(t, inline.Domains, decoded.Domains)
	assert.Equal(t, "a.example", inline.Domains[0].Name)

	srv, err := eppsim.NewServer(eppsim.Config{Seed: inline})
	require.NoError(t, err)
	assert.NotNil(t, srv)
}

// TestServicesSeedYAML shows INFRA-08 in a services: entry: the multi-line env value is exactly seedYAML, and
// the Compose health check is the exec form of healthcheckCmd.
func TestServicesSeedYAML(t *testing.T) {
	var svc struct {
		Services map[string]struct {
			Env map[string]string `yaml:"env"`
		} `yaml:"services"`
	}
	require.NoError(t, yaml.Unmarshal([]byte(servicesSeedYAML), &svc))
	assert.Equal(t, seedYAML, svc.Services["epp-mock"].Env["EPP_MOCK_SEED_YAML"])

	var compose struct {
		Services map[string]struct {
			Healthcheck struct {
				Test []string `yaml:"test"`
			} `yaml:"healthcheck"`
		} `yaml:"services"`
	}
	require.NoError(t, yaml.Unmarshal([]byte(composeHealthcheckYAML), &compose))
	assert.Equal(t, []string{"CMD", "/mock-epp-server", "healthcheck"}, compose.Services["epp"].Healthcheck.Test)
	assert.Equal(t, healthcheckCmd, strings.Join(compose.Services["epp"].Healthcheck.Test[1:], " "))
}

// TestVerifiedTLS shows INFRA-09: a client fetches the generated CA from GET /ca.pem and completes a verified
// handshake for localhost, and a fixed certificate and key pair loads with tls.LoadX509KeyPair. With a fixed
// pair the server has no generated CA, so /ca.pem answers 404 (covered by TestCAPEMFixedPair404 in
// cmd/mock-epp-server).
func TestVerifiedTLS(t *testing.T) {
	ctx := context.Background()
	caPEM, cert := newCA(t)
	srv := eppsim.New(eppsim.Config{})
	addr := startEPP(t, srv, cert)
	adminAddr := startAdmin(t, srv, "test-token", caPEM)

	got, err := adminclient.New(adminAddr, "test-token").CA(ctx)
	require.NoError(t, err)
	pool := x509.NewCertPool()
	require.True(t, pool.AppendCertsFromPEM(got))

	conn, err := tls.Dial("tcp", addr, &tls.Config{RootCAs: pool, ServerName: "localhost", MinVersion: tls.VersionTLS12})
	require.NoError(t, err)
	require.NoError(t, conn.Close())

	// Without the CA the handshake fails, which is why the CA is published.
	_, err = tls.Dial("tcp", addr, &tls.Config{ServerName: "localhost", MinVersion: tls.VersionTLS12})
	require.Error(t, err)

	// A fixed pair (EPP_MOCK_TLS_CERT / EPP_MOCK_TLS_KEY) is an ordinary PEM pair.
	dir := t.TempDir()
	keyDER, err := x509.MarshalECPrivateKey(cert.PrivateKey.(*ecdsa.PrivateKey))
	require.NoError(t, err)
	certFile, keyFile := filepath.Join(dir, "tls.crt"), filepath.Join(dir, "tls.key")
	require.NoError(t, os.WriteFile(certFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Certificate[0]}), 0o600))
	require.NoError(t, os.WriteFile(keyFile, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}), 0o600))
	pair, err := tls.LoadX509KeyPair(certFile, keyFile)
	require.NoError(t, err)
	assert.NotEmpty(t, pair.Certificate)
}

// TestAdminClient shows MOD-07: the stdlib admin client drives a running server.
func TestAdminClient(t *testing.T) {
	ctx := context.Background()
	srv := eppsim.New(eppsim.Config{})
	addr := startAdmin(t, srv, "test-token", nil)
	cl := adminclient.New(addr, "test-token")

	require.NoError(t, cl.Reset(ctx))

	_, err := cl.SetFaults(ctx, []byte(adminFaultsYAML), "application/yaml")
	require.NoError(t, err)
	got, err := cl.Faults(ctx)
	require.NoError(t, err)
	assert.Contains(t, string(got), `"login_mode": "always"`)

	require.NoError(t, cl.ClearFaults(ctx))
	got, err = cl.Faults(ctx)
	require.NoError(t, err)
	assert.NotContains(t, string(got), "login_mode")

	// No generated CA on this server: /ca.pem is a 404 error.
	_, err = cl.CA(ctx)
	require.Error(t, err)
}
