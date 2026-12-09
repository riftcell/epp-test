//go:build docker

package eppmock_test

import (
	"context"
	"crypto/tls"
	"encoding/binary"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go"

	"github.com/riftcell/epp-test/testcontainers/eppmock"
)

const ioTimeout = 10 * time.Second

func dialEPP(t *testing.T, addr string) *tls.Conn {
	t.Helper()
	// The mock regenerates a self-signed certificate on every start.
	conn, err := tls.Dial("tcp", addr, &tls.Config{InsecureSkipVerify: true}) //nolint:gosec // self-signed mock certificate
	if err != nil {
		t.Fatalf("tls dial %s: %v", addr, err)
	}
	t.Cleanup(func() {
		if cerr := conn.Close(); cerr != nil {
			t.Logf("close epp conn: %v", cerr)
		}
	})
	if err := conn.SetDeadline(time.Now().Add(ioTimeout)); err != nil {
		t.Fatalf("set deadline: %v", err)
	}
	return conn
}

// readEPPFrame reads one frame; the 4-byte length includes the header itself (RFC 5734).
func readEPPFrame(t *testing.T, r io.Reader) string {
	t.Helper()
	var hdr [4]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		t.Fatalf("read epp header: %v", err)
	}
	n := binary.BigEndian.Uint32(hdr[:])
	if n <= 4 {
		t.Fatalf("epp frame length %d, want > 4", n)
	}
	body := make([]byte, n-4)
	if _, err := io.ReadFull(r, body); err != nil {
		t.Fatalf("read epp body: %v", err)
	}
	return string(body)
}

func writeEPPFrame(t *testing.T, w io.Writer, body string) {
	t.Helper()
	buf := make([]byte, 4, 4+len(body))
	binary.BigEndian.PutUint32(buf, uint32(4+len(body))) //nolint:gosec // test payloads are tiny
	buf = append(buf, body...)
	if _, err := w.Write(buf); err != nil {
		t.Fatalf("write epp frame: %v", err)
	}
}

// writeRRIFrame writes a frame whose 4-byte length covers the body only.
func writeRRIFrame(t *testing.T, w io.Writer, body string) {
	t.Helper()
	buf := make([]byte, 4, 4+len(body))
	binary.BigEndian.PutUint32(buf, uint32(len(body))) //nolint:gosec // test payloads are tiny
	buf = append(buf, body...)
	if _, err := w.Write(buf); err != nil {
		t.Fatalf("write rri frame: %v", err)
	}
}

func readRRIFrame(t *testing.T, r io.Reader) string {
	t.Helper()
	var hdr [4]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		t.Fatalf("read rri header: %v", err)
	}
	body := make([]byte, binary.BigEndian.Uint32(hdr[:]))
	if _, err := io.ReadFull(r, body); err != nil {
		t.Fatalf("read rri body: %v", err)
	}
	return string(body)
}

func startEPP(t *testing.T, opts ...eppmock.Option) string {
	t.Helper()
	testcontainers.SkipIfProviderIsNotHealthy(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	c, err := eppmock.RunEPP(ctx, opts...)
	if c != nil {
		testcontainers.CleanupContainer(t, c)
	}
	if err != nil {
		t.Fatalf("RunEPP: %v", err)
	}
	addr, err := c.Addr(ctx)
	if err != nil {
		t.Fatalf("Addr: %v", err)
	}
	return addr
}

func TestRunEPP_Greeting(t *testing.T) {
	addr := startEPP(t)
	conn := dialEPP(t, addr)
	if got := readEPPFrame(t, conn); !strings.Contains(got, "<greeting") {
		t.Fatalf("first frame is not a greeting: %q", got)
	}
}

func TestRunEPP_WithSAN(t *testing.T) {
	addr := startEPP(t, eppmock.WithSAN("epp-mock"))
	conn := dialEPP(t, addr)
	found := false
	for _, cert := range conn.ConnectionState().PeerCertificates {
		for _, name := range cert.DNSNames {
			if name == "epp-mock" {
				found = true
			}
		}
	}
	if !found {
		t.Fatalf("certificate DNSNames do not contain epp-mock: %v", conn.ConnectionState().PeerCertificates[0].DNSNames)
	}
}

func TestRunEPP_WithArgs(t *testing.T) {
	addr := startEPP(t, eppmock.WithArgs("--login-mode=always"))
	conn := dialEPP(t, addr)
	_ = readEPPFrame(t, conn)
	writeEPPFrame(t, conn, `<?xml version="1.0" encoding="UTF-8"?>
<epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><command><login>
<clID>any-user</clID><pw>any-password</pw>
<options><version>1.0</version><lang>en</lang></options>
<svcs><objURI>urn:ietf:params:xml:ns:domain-1.0</objURI></svcs>
</login><clTRID>tc-1</clTRID></command></epp>`)
	if got := readEPPFrame(t, conn); !strings.Contains(got, `code="2200"`) {
		t.Fatalf("login response lacks result code 2200: %q", got)
	}
}

func TestRunRRI_Login(t *testing.T) {
	testcontainers.SkipIfProviderIsNotHealthy(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	c, err := eppmock.RunRRI(ctx)
	if c != nil {
		testcontainers.CleanupContainer(t, c)
	}
	if err != nil {
		t.Fatalf("RunRRI: %v", err)
	}
	addr, err := c.Addr(ctx)
	if err != nil {
		t.Fatalf("Addr: %v", err)
	}
	conn, err := net.DialTimeout("tcp", addr, ioTimeout)
	if err != nil {
		t.Fatalf("dial %s: %v", addr, err)
	}
	t.Cleanup(func() {
		if cerr := conn.Close(); cerr != nil {
			t.Logf("close rri conn: %v", cerr)
		}
	})
	if err := conn.SetDeadline(time.Now().Add(ioTimeout)); err != nil {
		t.Fatalf("set deadline: %v", err)
	}

	writeRRIFrame(t, conn, "Version: 5.0\nAction: LOGIN\nUser: x\nPassword: 5f4dcc3b5aa765d61d8327deb882cf99\n")
	if got := strings.ToLower(readRRIFrame(t, conn)); !strings.Contains(got, "result: success") {
		t.Fatalf("login response lacks RESULT: success: %q", got)
	}
	writeRRIFrame(t, conn, "Version: 5.0\nAction: LOGOUT\n")
	if got := strings.ToLower(readRRIFrame(t, conn)); !strings.Contains(got, "result: success") {
		t.Fatalf("logout response lacks RESULT: success: %q", got)
	}
}
