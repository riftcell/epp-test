//go:build docker

package eppmock_test

import (
	"context"
	"crypto/tls"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go"

	"github.com/riftcell/epp-test/testcontainers/eppmock"
)

// eppSession dials addr, reads the greeting and logs in as clID.
func eppSession(t *testing.T, addr, clID string) *tls.Conn {
	t.Helper()
	conn := dialEPP(t, addr)
	_ = readEPPFrame(t, conn)
	writeEPPFrame(t, conn, `<?xml version="1.0" encoding="UTF-8"?>
<epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><command><login>
<clID>`+clID+`</clID><pw>any-password</pw>
<options><version>1.0</version><lang>en</lang></options>
<svcs><objURI>urn:ietf:params:xml:ns:domain-1.0</objURI><objURI>urn:ietf:params:xml:ns:contact-1.0</objURI><objURI>urn:ietf:params:xml:ns:host-1.0</objURI></svcs>
</login><clTRID>tc-login</clTRID></command></epp>`)
	if got := readEPPFrame(t, conn); !strings.Contains(got, `code="1000"`) {
		t.Fatalf("login failed: %q", got)
	}
	return conn
}

// cmd wraps inner in an EPP command envelope, sends it and returns the response.
func cmd(t *testing.T, conn *tls.Conn, inner, clTRID string) string {
	t.Helper()
	writeEPPFrame(t, conn, `<?xml version="1.0" encoding="UTF-8"?>
<epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><command>`+inner+`<clTRID>`+clTRID+`</clTRID></command></epp>`)
	return readEPPFrame(t, conn)
}

func domainCmd(verb, name string) string {
	return `<` + verb + `><domain:` + verb + ` xmlns:domain="urn:ietf:params:xml:ns:domain-1.0"><domain:name>` + name + `</domain:name></domain:` + verb + `></` + verb + `>`
}

func startEPPC(t *testing.T, opts ...eppmock.Option) (*eppmock.EPPContainer, string) {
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
	return c, addr
}

func td(name string) string { return filepath.Join("testdata", name) }

func TestRunEPP_WithSeed(t *testing.T) {
	_, addr := startEPPC(t, eppmock.WithSeed(td("seed.yaml")))
	conn := eppSession(t, addr, "reg-a")
	got := cmd(t, conn, domainCmd("info", "a.example"), "tc-2")
	if !strings.Contains(got, `code="1000"`) || !strings.Contains(got, "<domain:name>a.example</domain:name>") {
		t.Fatalf("seeded domain not returned: %q", got)
	}
}

func TestRunEPP_WithFixtures(t *testing.T) {
	_, addr := startEPPC(t, eppmock.WithFixtures(td("fixtures.yaml")))
	conn := eppSession(t, addr, "reg-a")
	got := cmd(t, conn, `<create><domain:create xmlns:domain="urn:ietf:params:xml:ns:domain-1.0"><domain:name>tc-fail-1.example</domain:name><domain:period unit="y">1</domain:period><domain:authInfo><domain:pw>secret</domain:pw></domain:authInfo></domain:create></create>`, "tc-2")
	if !strings.Contains(got, `code="2400"`) || !strings.Contains(got, "Command failed (fixture)") {
		t.Fatalf("fixture response not returned: %q", got)
	}
}

func TestRunEPP_WithReplay(t *testing.T) {
	_, addr := startEPPC(t, eppmock.WithReplay(td("replay.yaml")))
	conn := eppSession(t, addr, "reg-a")
	got := cmd(t, conn, domainCmd("info", "replayed.example"), "tc-2")
	if !strings.Contains(got, `code="1000"`) || !strings.Contains(got, "TC1-REPLAY") {
		t.Fatalf("recorded response not replayed: %q", got)
	}
}

func TestRunEPP_WithReplayStrict(t *testing.T) {
	_, addr := startEPPC(t, eppmock.WithReplay(td("replay.yaml")), eppmock.WithReplayStrict())
	conn := eppSession(t, addr, "reg-a")
	got := cmd(t, conn, domainCmd("info", "other.example"), "tc-2")
	if !strings.Contains(got, `code="2400"`) {
		t.Fatalf("strict replay did not reject unmatched command: %q", got)
	}
}

func TestRunEPP_ResetRestoresSeed(t *testing.T) {
	c, addr := startEPPC(t, eppmock.WithSeed(td("seed.yaml")), eppmock.WithAdmin())
	conn := eppSession(t, addr, "reg-a")
	got := cmd(t, conn, domainCmd("delete", "a.example"), "tc-2")
	if !strings.Contains(got, `code="1000"`) && !strings.Contains(got, `code="1001"`) {
		t.Fatalf("delete failed: %q", got)
	}
	if got := cmd(t, conn, domainCmd("info", "a.example"), "tc-3"); !strings.Contains(got, `code="2303"`) {
		t.Fatalf("domain still present after delete: %q", got)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := c.Reset(ctx); err != nil {
		t.Fatalf("Reset: %v", err)
	}
	conn2 := eppSession(t, addr, "reg-a")
	if got := cmd(t, conn2, domainCmd("info", "a.example"), "tc-4"); !strings.Contains(got, `code="1000"`) {
		t.Fatalf("seed not restored after Reset: %q", got)
	}
}

func readTD(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(td(name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestSeedBytesDocker(t *testing.T) {
	_, addr := startEPPC(t, eppmock.WithSeedBytes(readTD(t, "seed.yaml")))
	conn := eppSession(t, addr, "reg-a")
	got := cmd(t, conn, domainCmd("info", "a.example"), "tc-2")
	if !strings.Contains(got, `code="1000"`) || !strings.Contains(got, "<domain:name>a.example</domain:name>") {
		t.Fatalf("seeded domain not returned: %q", got)
	}
}

func TestFixturesBytesDocker(t *testing.T) {
	_, addr := startEPPC(t, eppmock.WithFixturesBytes(readTD(t, "fixtures.yaml")))
	conn := eppSession(t, addr, "reg-a")
	got := cmd(t, conn, `<create><domain:create xmlns:domain="urn:ietf:params:xml:ns:domain-1.0"><domain:name>tc-fail-1.example</domain:name><domain:period unit="y">1</domain:period><domain:authInfo><domain:pw>secret</domain:pw></domain:authInfo></domain:create></create>`, "tc-2")
	if !strings.Contains(got, `code="2400"`) || !strings.Contains(got, "Command failed (fixture)") {
		t.Fatalf("fixture response not returned: %q", got)
	}
}

func TestReplayBytesDocker(t *testing.T) {
	_, addr := startEPPC(t, eppmock.WithReplayBytes(readTD(t, "replay.yaml")), eppmock.WithReplayStrict())
	conn := eppSession(t, addr, "reg-a")
	got := cmd(t, conn, domainCmd("info", "replayed.example"), "tc-2")
	if !strings.Contains(got, `code="1000"`) || !strings.Contains(got, "TC1-REPLAY") {
		t.Fatalf("recorded response not replayed: %q", got)
	}
}
