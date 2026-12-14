//go:build unit

package proxy

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseUpstream(t *testing.T) {
	h, p, err := ParseUpstream("epp.example.net:700")
	require.NoError(t, err)
	assert.Equal(t, "epp.example.net", h)
	assert.Equal(t, "700", p)
	h, _, err = ParseUpstream("[2001:db8::1]:700")
	require.NoError(t, err)
	assert.Equal(t, "2001:db8::1", h)
	for _, bad := range []string{"", "epp.example.net", ":700", "host:", "host:abc", "tls://host:700", "host:700/path", "host:0", "host:70000"} {
		_, _, err := ParseUpstream(bad)
		assert.Error(t, err, bad)
	}
}

// writePEMs writes a fake CA and a client cert/key into dir.
func writePEMs(t *testing.T, dir string) (ca, cert, key string) {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "test"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &k.PublicKey, k)
	require.NoError(t, err)
	kd, err := x509.MarshalECPrivateKey(k)
	require.NoError(t, err)
	ca = filepath.Join(dir, "ca.pem")
	cert = filepath.Join(dir, "c.pem")
	key = filepath.Join(dir, "k.pem")
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	require.NoError(t, os.WriteFile(ca, certPEM, 0o600))
	require.NoError(t, os.WriteFile(cert, certPEM, 0o600))
	require.NoError(t, os.WriteFile(key, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: kd}), 0o600))
	return ca, cert, key
}

func TestBuildUpstreamTLS(t *testing.T) {
	dir := t.TempDir()
	ca, cert, key := writePEMs(t, dir)

	cfg, err := BuildUpstreamTLS("epp.example.net", "", "", "")
	require.NoError(t, err)
	assert.Equal(t, "epp.example.net", cfg.ServerName)
	assert.Equal(t, uint16(0x0303), cfg.MinVersion)
	assert.Nil(t, cfg.RootCAs)
	assert.Empty(t, cfg.Certificates)
	assert.False(t, cfg.InsecureSkipVerify)
	assert.Nil(t, cfg.KeyLogWriter)

	cfg, err = BuildUpstreamTLS("h", cert, key, ca)
	require.NoError(t, err)
	assert.NotNil(t, cfg.RootCAs)
	assert.Len(t, cfg.Certificates, 1)

	_, err = BuildUpstreamTLS("h", cert, "", "")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "--upstream-cert and --upstream-key must be set together")

	bad := filepath.Join(dir, "bad.pem")
	require.NoError(t, os.WriteFile(bad, []byte("not pem"), 0o600))
	_, err = BuildUpstreamTLS("h", "", "", bad)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "--upstream-ca")
	assert.Contains(t, err.Error(), bad)
	assert.NotContains(t, err.Error(), "not pem")

	_, err = BuildUpstreamTLS("h", cert, bad, "")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "--upstream-cert/--upstream-key")
}

func TestCheckBind(t *testing.T) {
	for _, ok := range []string{"127.0.0.1:7700", "[::1]:7700", "localhost:7700"} {
		assert.NoError(t, CheckBind(ok, false), ok)
	}
	for _, bad := range []string{"0.0.0.0:7700", ":7700", "192.0.2.10:7700", "example.net:7700"} {
		err := CheckBind(bad, false)
		require.Error(t, err, bad)
		assert.Contains(t, err.Error(), "--allow-nonloopback-proxy")
		assert.NoError(t, CheckBind(bad, true))
	}
}
