//go:build docker

package eppmock_test

import (
	"context"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go"

	"github.com/riftcell/epp-test/testcontainers/eppmock"
)

const ioTimeout = 10 * time.Second

// testImage returns the image under test: $EPPMOCK_IMAGE or the module default.
func testImage(t *testing.T) string {
	t.Helper()
	if img := os.Getenv("EPPMOCK_IMAGE"); img != "" {
		return img
	}
	return eppmock.DefaultImage
}

// unlabelledImage returns an image without a version label, or skips.
func unlabelledImage(t *testing.T) string {
	t.Helper()
	img := os.Getenv("EPPMOCK_UNLABELLED_IMAGE")
	if img == "" {
		t.Skip("EPPMOCK_UNLABELLED_IMAGE not set; run make test-testcontainers-local")
	}
	return img
}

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
	opts = append([]eppmock.Option{eppmock.WithImage(testImage(t))}, opts...)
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
	c, err := eppmock.RunRRI(ctx, eppmock.WithImage(testImage(t)))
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

func TestRunEPP_ImageTooOld(t *testing.T) {
	testcontainers.SkipIfProviderIsNotHealthy(t)
	img := unlabelledImage(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	start := time.Now()
	c, err := eppmock.RunEPP(ctx, eppmock.WithImage(img), eppmock.WithMode(eppmock.ModeStateful), eppmock.WithStartupTimeout(60*time.Second))
	if c != nil {
		testcontainers.CleanupContainer(t, c)
	}
	if err == nil {
		t.Fatal("RunEPP succeeded against an unlabelled image")
	}
	if !errors.Is(err, eppmock.ErrImageTooOld) {
		t.Fatalf("error is not ErrImageTooOld: %v", err)
	}
	for _, want := range []string{"WithMode requires image >= 1.3.0", "reports none"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error %q lacks %q", err, want)
		}
	}
	if d := time.Since(start); d > 20*time.Second {
		t.Fatalf("gate took %s; expected fail-fast", d)
	}
}

func TestRunEPP_OldImagePlainOptions(t *testing.T) {
	img := unlabelledImage(t)
	addr := startEPP(t, eppmock.WithImage(img), eppmock.WithSAN("epp-mock"))
	conn := dialEPP(t, addr)
	if got := readEPPFrame(t, conn); !strings.Contains(got, "<greeting") {
		t.Fatalf("first frame is not a greeting: %q", got)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	c, err := eppmock.RunRRI(ctx, eppmock.WithImage(img))
	if c != nil {
		testcontainers.CleanupContainer(t, c)
	}
	if err != nil {
		t.Fatalf("RunRRI against unlabelled image: %v", err)
	}
}

func TestRunEPP_LabelledImageAccepted(t *testing.T) {
	addr := startEPP(t, eppmock.WithMode(eppmock.ModeStateful))
	conn := dialEPP(t, addr)
	if got := readEPPFrame(t, conn); !strings.Contains(got, "<greeting") {
		t.Fatalf("first frame is not a greeting: %q", got)
	}
}

func containerLogs(ctx context.Context, t *testing.T, c *eppmock.EPPContainer) string {
	t.Helper()
	r, err := c.Logs(ctx)
	if err != nil {
		t.Fatalf("Logs: %v", err)
	}
	defer func() { _ = r.Close() }()
	b, err := io.ReadAll(r)
	if err != nil {
		t.Fatalf("read logs: %v", err)
	}
	return string(b)
}

func runEPP(ctx context.Context, t *testing.T, opts ...eppmock.Option) *eppmock.EPPContainer {
	t.Helper()
	testcontainers.SkipIfProviderIsNotHealthy(t)
	opts = append([]eppmock.Option{eppmock.WithImage(testImage(t))}, opts...)
	c, err := eppmock.RunEPP(ctx, opts...)
	if c != nil {
		testcontainers.CleanupContainer(t, c)
	}
	if err != nil {
		t.Fatalf("RunEPP: %v", err)
	}
	return c
}

func TestRunEPP_OptionBanners(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	c := runEPP(ctx, t, eppmock.WithMode(eppmock.ModeStateful), eppmock.WithProfile(eppmock.ProfileNicat),
		eppmock.WithStateScope(eppmock.ScopeRegistrar), eppmock.WithClockStart(time.Date(2026, 1, 15, 10, 0, 0, 0, time.UTC)))
	logs := containerLogs(ctx, t, c)
	for _, want := range []string{"profile=nicat (", "state-scope=registrar", "clock-start=2026-01-15T10:00:00Z", "mode=stateful", "mock-epp-server listening on"} {
		if !strings.Contains(logs, want) {
			t.Errorf("logs lack %q:\n%s", want, logs)
		}
	}
}

func TestRunEPP_Stateless(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	c := runEPP(ctx, t, eppmock.WithMode(eppmock.ModeStateless))
	if logs := containerLogs(ctx, t, c); !strings.Contains(logs, "mode=stateless") {
		t.Fatalf("logs lack mode=stateless:\n%s", logs)
	}
}

func TestRunEPP_AdminReset(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	c := runEPP(ctx, t, eppmock.WithAdmin())
	addr, err := c.AdminAddr(ctx)
	if err != nil {
		t.Fatalf("AdminAddr: %v", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+addr+"/healthz", http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("healthz: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("healthz status %d", resp.StatusCode)
	}
	if err := c.Reset(ctx); err != nil {
		t.Fatalf("Reset: %v", err)
	}
}

func TestRunEPP_AdminFixedToken(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	c := runEPP(ctx, t, eppmock.WithAdmin(), eppmock.WithAdminToken("tc-fixed-token"))
	addr, err := c.AdminAddr(ctx)
	if err != nil {
		t.Fatalf("AdminAddr: %v", err)
	}
	get := func(auth string) int {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+addr+"/state", http.NoBody)
		if err != nil {
			t.Fatal(err)
		}
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("state: %v", err)
		}
		_ = resp.Body.Close()
		return resp.StatusCode
	}
	if got := get("Bearer tc-fixed-token"); got != http.StatusOK {
		t.Fatalf("authorized /state = %d", got)
	}
	if got := get(""); got != http.StatusUnauthorized {
		t.Fatalf("unauthorized /state = %d", got)
	}
}
