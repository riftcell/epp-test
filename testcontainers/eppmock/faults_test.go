package eppmock

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"strings"
	"testing"
	"time"

	"github.com/riftcell/epp-test/pkg/fault"
)

func TestFaultsDecode(t *testing.T) {
	c, rec := adminServer(t, 200, `{"connect_delay":"2s","login_mode":"flap"}`)
	p, err := c.Faults(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if p.ConnectDelay != "2s" || p.LoginMode != "flap" || rec.method != "GET" || rec.path != "/faults" || rec.auth != "Bearer tok" {
		t.Fatalf("p=%+v rec=%+v", p, rec)
	}
}

func TestSetFaultsJSON(t *testing.T) {
	c, rec := adminServer(t, 200, `{}`)
	if err := c.SetFaults(context.Background(), fault.FaultProfile{ConnectDelay: "1s"}); err != nil {
		t.Fatal(err)
	}
	if rec.method != "PUT" || rec.path != "/faults" || !strings.Contains(rec.body, `"connect_delay":"1s"`) {
		t.Fatalf("rec=%+v", rec)
	}
}

func TestSetFaultsYAML(t *testing.T) {
	c, rec := adminServer(t, 200, `{}`)
	if err := c.SetFaultsYAML(context.Background(), "connect_delay: 1s\n"); err != nil {
		t.Fatal(err)
	}
	if rec.method != "PUT" || rec.body != "connect_delay: 1s\n" {
		t.Fatalf("rec=%+v", rec)
	}
}

func TestSetFaultsRejected(t *testing.T) {
	c, _ := adminServer(t, 400, `{"error":"bad login_mode"}`)
	err := c.SetFaultsYAML(context.Background(), "login_mode: x")
	if err == nil || !strings.Contains(err.Error(), "bad login_mode") {
		t.Fatalf("err=%v", err)
	}
}

func TestClearFaults(t *testing.T) {
	c, rec := adminServer(t, 200, `{}`)
	if err := c.ClearFaults(context.Background()); err != nil {
		t.Fatal(err)
	}
	if rec.method != "DELETE" || rec.path != "/faults" {
		t.Fatalf("rec=%+v", rec)
	}
}

func testCAPEM(t *testing.T) string {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "test ca"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}

func TestCAAndPool(t *testing.T) {
	c, rec := adminServer(t, 200, testCAPEM(t))
	b, err := c.CA(context.Background())
	if err != nil || !strings.Contains(string(b), "BEGIN CERTIFICATE") || rec.path != "/ca.pem" {
		t.Fatalf("err=%v rec=%+v", err, rec)
	}
	if _, err := c.CAPool(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestCAPoolInvalidPEM(t *testing.T) {
	c, _ := adminServer(t, 200, "not pem")
	if _, err := c.CAPool(context.Background()); err == nil {
		t.Fatal("want error")
	}
}

func TestCANotFound(t *testing.T) {
	c, _ := adminServer(t, 404, "fixed certificate in use")
	_, err := c.CA(context.Background())
	if err == nil || !strings.Contains(err.Error(), "fixed certificate in use") {
		t.Fatalf("err=%v", err)
	}
}

func TestFaultHelpersAdminDisabled(t *testing.T) {
	c := &EPPContainer{}
	if _, err := c.Faults(context.Background()); err == nil {
		t.Fatal("want ErrAdminDisabled")
	}
	if _, err := c.CA(context.Background()); err == nil {
		t.Fatal("want ErrAdminDisabled")
	}
}
