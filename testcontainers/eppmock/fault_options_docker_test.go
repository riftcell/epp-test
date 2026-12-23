//go:build docker

package eppmock_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"io"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go"

	"github.com/riftcell/epp-test/testcontainers/eppmock"
)

// requireImage15 skips the test when err says the image is older than 1.5.0 (the options under test are gated
// at 1.5.0) and fails on any other error. make test-testcontainers-local labels its dev image 1.5.0-dev, so the
// tests run there; against a published v1.4.x image they skip.
func requireImage15(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		return
	}
	if errors.Is(err, eppmock.ErrImageTooOld) {
		t.Skipf("image reports a version below 1.5.0: %v", err)
	}
	t.Fatalf("run container: %v", err)
}

func startEPP15(t *testing.T, opts ...eppmock.Option) (*eppmock.EPPContainer, string) {
	t.Helper()
	testcontainers.SkipIfProviderIsNotHealthy(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	c, err := eppmock.RunEPP(ctx, append([]eppmock.Option{eppmock.WithImage(testImage(t))}, opts...)...)
	if c != nil {
		testcontainers.CleanupContainer(t, c)
	}
	requireImage15(t, err)
	addr, err := c.Addr(ctx)
	if err != nil {
		t.Fatalf("Addr: %v", err)
	}
	return c, addr
}

func TestFaultProfileYAMLDocker(t *testing.T) {
	c, _ := startEPP15(t, eppmock.WithAdmin(), eppmock.WithFaultProfileYAML("response_delay: 1ms\n"))
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	p, err := c.Faults(ctx)
	if err != nil {
		t.Fatalf("Faults: %v", err)
	}
	if p.ResponseDelay != "1ms" {
		t.Errorf("ResponseDelay = %q, want 1ms", p.ResponseDelay)
	}
	p.ResponseDelay = "2ms"
	if err := c.SetFaults(ctx, p); err != nil {
		t.Fatalf("SetFaults: %v", err)
	}
	if got, err := c.Faults(ctx); err != nil || got.ResponseDelay != "2ms" {
		t.Fatalf("after SetFaults: %+v, %v", got, err)
	}
	if err := c.ClearFaults(ctx); err != nil {
		t.Fatalf("ClearFaults: %v", err)
	}
	if got, err := c.Faults(ctx); err != nil || got.ResponseDelay != "" {
		t.Fatalf("after ClearFaults: %+v, %v", got, err)
	}
}

func TestSeedYAMLDocker(t *testing.T) {
	c, _ := startEPP15(t, eppmock.WithAdmin(), eppmock.WithSeedYAML(string(readTD(t, "seed.yaml"))))
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	raw, err := c.RegistryState(ctx, "reg-a")
	if err != nil {
		t.Fatalf("RegistryState: %v", err)
	}
	if !strings.Contains(string(raw), "a.example") {
		t.Errorf("seeded domain missing from state: %s", raw)
	}
}

func TestCAPoolVerifiedHandshakeDocker(t *testing.T) {
	c, addr := startEPP15(t, eppmock.WithAdmin(), eppmock.WithSplitWrites(16, time.Millisecond))
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	pool, err := c.CAPool(ctx)
	if err != nil {
		t.Fatalf("CAPool: %v", err)
	}
	conn, err := tls.Dial("tcp", addr, &tls.Config{RootCAs: pool, ServerName: "localhost", MinVersion: tls.VersionTLS12})
	if err != nil {
		t.Fatalf("verified handshake: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if got := readEPPFrame(t, conn); !strings.Contains(got, "<greeting>") {
		t.Errorf("greeting not reassembled from split writes: %q", got)
	}
}

// writeSelfSignedPair writes a fresh ECDSA localhost certificate and key into dir and returns the paths and a pool trusting the certificate.
func writeSelfSignedPair(t *testing.T, dir string) (certPath, keyPath string, pool *x509.CertPool) {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "localhost"},
		DNSNames:     []string{"localhost"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalECPrivateKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	certPath, keyPath = filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem")
	if err := os.WriteFile(certPath, certPEM, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}), 0o600); err != nil {
		t.Fatal(err)
	}
	pool = x509.NewCertPool()
	pool.AppendCertsFromPEM(certPEM)
	return certPath, keyPath, pool
}

func TestTLSFilesDocker(t *testing.T) {
	certPath, keyPath, pool := writeSelfSignedPair(t, t.TempDir())
	_, addr := startEPP15(t, eppmock.WithTLSFiles(certPath, keyPath))
	conn, err := tls.Dial("tcp", addr, &tls.Config{RootCAs: pool, ServerName: "localhost", MinVersion: tls.VersionTLS12})
	if err != nil {
		t.Fatalf("handshake against the fixed certificate: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if got := readEPPFrame(t, conn); !strings.Contains(got, "<greeting>") {
		t.Errorf("no greeting: %q", got)
	}
}

func TestMalformedFrameRRIDocker(t *testing.T) {
	testcontainers.SkipIfProviderIsNotHealthy(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	c, err := eppmock.RunRRI(ctx, eppmock.WithImage(testImage(t)), eppmock.WithMalformedFrame("length_huge"))
	if c != nil {
		testcontainers.CleanupContainer(t, c)
	}
	requireImage15(t, err)
	addr, err := c.Addr(ctx)
	if err != nil {
		t.Fatal(err)
	}
	conn, err := net.DialTimeout("tcp", addr, ioTimeout)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if err := conn.SetDeadline(time.Now().Add(ioTimeout)); err != nil {
		t.Fatal(err)
	}
	writeRRIFrame(t, conn, "Version: 5.0\nAction: LOGIN\nUser: x\nPassword: 5f4dcc3b5aa765d61d8327deb882cf99\n")
	if got := strings.ToLower(readRRIFrame(t, conn)); !strings.Contains(got, "result: success") {
		t.Fatalf("login must stay well-formed, got %q", got)
	}
	writeRRIFrame(t, conn, "Version: 5.0\nAction: CHECK\nObject: domain\nDomain: example.de\n")
	var hdr [4]byte
	if _, err := io.ReadFull(conn, hdr[:]); err != nil {
		t.Fatalf("read malformed header: %v", err)
	}
	if hdr != [4]byte{0xFF, 0xFF, 0xFF, 0xFF} {
		t.Errorf("header = % x, want ff ff ff ff", hdr)
	}
}

func TestHealthyDocker(t *testing.T) {
	testcontainers.SkipIfProviderIsNotHealthy(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	epp, err := eppmock.RunEPP(ctx, eppmock.WithImage(testImage(t)))
	if epp != nil {
		testcontainers.CleanupContainer(t, epp)
	}
	if err != nil {
		t.Fatalf("RunEPP: %v", err)
	}
	rri, err := eppmock.RunRRI(ctx, eppmock.WithImage(testImage(t)))
	if rri != nil {
		testcontainers.CleanupContainer(t, rri)
	}
	if err != nil {
		t.Fatalf("RunRRI: %v", err)
	}
	for name, ctr := range map[string]*testcontainers.DockerContainer{"epp": epp.DockerContainer, "rri": rri.DockerContainer} {
		deadline := time.Now().Add(90 * time.Second)
		status := ""
		for time.Now().Before(deadline) {
			st, err := ctr.State(ctx)
			if err != nil {
				t.Fatalf("%s State: %v", name, err)
			}
			if st.Health != nil {
				status = string(st.Health.Status)
			}
			if status == "healthy" {
				break
			}
			time.Sleep(time.Second)
		}
		if status != "healthy" {
			if name == "epp" && status == "" {
				t.Skip("image has no HEALTHCHECK (older than 1.5.0)")
			}
			t.Errorf("%s health = %q, want healthy", name, status)
		}
	}
}
