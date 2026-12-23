//go:build unit

package main

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/pkg/epp/frame"
)

func parseCA(t *testing.T, caPEM []byte) (*x509.Certificate, *x509.CertPool) {
	t.Helper()
	b, _ := pem.Decode(caPEM)
	require.NotNil(t, b)
	ca, err := x509.ParseCertificate(b.Bytes)
	require.NoError(t, err)
	pool := x509.NewCertPool()
	pool.AddCert(ca)
	return ca, pool
}

func TestGenerateCAAndLeaf(t *testing.T) {
	leaf, caPEM, err := generateCAAndLeaf([]string{"epp.example", "10.1.2.3"})
	require.NoError(t, err)
	ca, pool := parseCA(t, caPEM)
	assert.True(t, ca.IsCA)
	assert.NotZero(t, ca.KeyUsage&x509.KeyUsageCertSign)

	require.Len(t, leaf.Certificate, 1, "leaf only in the chain")
	lc, err := x509.ParseCertificate(leaf.Certificate[0])
	require.NoError(t, err)
	assert.False(t, lc.IsCA)
	assert.Contains(t, lc.ExtKeyUsage, x509.ExtKeyUsageServerAuth)

	for _, name := range []string{"localhost", "epp.example", "127.0.0.1", "::1", "10.1.2.3"} {
		_, err := lc.Verify(x509.VerifyOptions{Roots: pool, DNSName: name})
		assert.NoError(t, err, name)
	}
	if h, err := os.Hostname(); err == nil && h != "" {
		assert.Contains(t, lc.DNSNames, h)
	}
}

func TestGeneratedCAHandshake(t *testing.T) {
	leaf, caPEM, err := generateCAAndLeaf(nil)
	require.NoError(t, err)
	_, pool := parseCA(t, caPEM)

	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{leaf}, MinVersion: tls.VersionTLS12})
	require.NoError(t, err)
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		_, _ = c.Write([]byte("x"))
		_ = c.Close()
	}()
	c, err := tls.Dial("tcp", ln.Addr().String(), &tls.Config{RootCAs: pool, ServerName: "localhost", MinVersion: tls.VersionTLS12})
	require.NoError(t, err)
	_ = c.Close()
}

func TestLoadFixedCert(t *testing.T) {
	dir := t.TempDir()
	_, err := loadFixedCert(filepath.Join(dir, "no.crt"), filepath.Join(dir, "no.key"))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "no.crt")
}

func TestTLSCertWithoutKeyExits2(t *testing.T) {
	code, stderr := runExit(t, "-addr", "127.0.0.1:0", "-tls-cert", "/nonexistent.crt")
	assert.Equal(t, 2, code)
	assert.Contains(t, stderr, "-tls-cert")
	assert.Contains(t, stderr, "-tls-key")
}

func freeAddr(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	a := l.Addr().String()
	require.NoError(t, l.Close())
	return a
}

func startBinary(t *testing.T, args ...string) {
	t.Helper()
	cmd := exec.Command(builtBinary(t), args...) //nolint:gosec // test-built binary
	require.NoError(t, cmd.Start())
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
	})
}

func adminGet(t *testing.T, addr, path, token string) (int, []byte) {
	t.Helper()
	var lastErr error
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		req, err := http.NewRequest(http.MethodGet, "http://"+addr+path, nil)
		require.NoError(t, err)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		return resp.StatusCode, body
	}
	t.Fatalf("admin not ready: %v", lastErr)
	return 0, nil
}

func TestCAEndToEnd(t *testing.T) {
	addr, adm := freeAddr(t), freeAddr(t)
	caFile := filepath.Join(t.TempDir(), "ca.pem")
	startBinary(t, "-addr", addr, "-admin-addr", adm, "-admin-token", "tok", "-ca-file", caFile)

	code, _ := adminGet(t, adm, "/ca.pem", "")
	assert.Equal(t, http.StatusUnauthorized, code)

	code, body := adminGet(t, adm, "/ca.pem", "tok")
	require.Equal(t, http.StatusOK, code)
	assert.NotContains(t, string(body), "PRIVATE KEY")
	_, pool := parseCA(t, body)

	var conn *tls.Conn
	var err error
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		conn, err = tls.Dial("tcp", addr, &tls.Config{RootCAs: pool, ServerName: "localhost", MinVersion: tls.VersionTLS12})
		if err == nil {
			break
		}
	}
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	require.NoError(t, conn.SetDeadline(time.Now().Add(10*time.Second)))
	greeting, err := frame.ReadFrame(conn)
	require.NoError(t, err)
	assert.Contains(t, string(greeting), "greeting")

	onDisk, err := os.ReadFile(caFile)
	require.NoError(t, err)
	assert.Equal(t, string(body), string(onDisk))
	st, err := os.Stat(caFile)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o644), st.Mode().Perm())
}

func TestCAPEMFixedPair404(t *testing.T) {
	dir := t.TempDir()
	leaf, _, err := generateCAAndLeaf(nil)
	require.NoError(t, err)
	certPath, keyPath := filepath.Join(dir, "s.crt"), filepath.Join(dir, "s.key")
	require.NoError(t, os.WriteFile(certPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: leaf.Certificate[0]}), 0o600))
	keyDER, err := x509.MarshalPKCS8PrivateKey(leaf.PrivateKey)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}), 0o600))

	addr, adm := freeAddr(t), freeAddr(t)
	startBinary(t, "-addr", addr, "-admin-addr", adm, "-admin-token", "tok", "-tls-cert", certPath, "-tls-key", keyPath, "-san", "ignored.example")
	code, body := adminGet(t, adm, "/ca.pem", "tok")
	assert.Equal(t, http.StatusNotFound, code)
	assert.True(t, strings.Contains(string(body), "{"), "JSON error body: %s", body)
}
