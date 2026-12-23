//go:build docker

package eppmock_test

import (
	"context"
	"crypto/md5" //nolint:gosec // DENIC RRI requires the MD5 hex digest of the password
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	gorri "github.com/DENICeG/go-rriclient/pkg/rri"
	"github.com/testcontainers/testcontainers-go"

	"github.com/riftcell/epp-test/testcontainers/eppmock"
)

// TestRRIConformanceImage drives the built mock-rri-server image with the official go-rriclient: a shorter
// version of the offline full-surface test, plus the admin readback and metrics routes.
func TestRRIConformanceImage(t *testing.T) {
	testcontainers.SkipIfProviderIsNotHealthy(t)
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()

	c, err := eppmock.RunRRI(ctx, eppmock.WithImage(testImage(t)), eppmock.WithRRIStateful(),
		eppmock.WithRRIPreset("denic-test"), eppmock.WithAdmin(), eppmock.WithAdminToken("conformance-token"))
	if c != nil {
		testcontainers.CleanupContainer(t, c)
	}
	if errors.Is(err, eppmock.ErrImageTooOld) {
		t.Skipf("image too old for the stateful RRI conformance pass: %v", err)
	}
	if err != nil {
		t.Fatalf("RunRRI: %v", err)
	}
	addr, err := c.Addr(ctx)
	if err != nil {
		t.Fatal(err)
	}

	pw := md5.Sum([]byte("pw")) //nolint:gosec // see import
	pwHex := hex.EncodeToString(pw[:])
	dial := func(network, address string, _ *tls.Config) (gorri.TLSConnection, error) {
		return net.DialTimeout(network, address, ioTimeout)
	}
	login := func(user string) *gorri.Client {
		t.Helper()
		cl, err := gorri.NewClient(addr, &gorri.ClientConfig{TLSDialHandler: dial})
		if err != nil {
			t.Fatalf("NewClient: %v", err)
		}
		t.Cleanup(func() { _ = cl.Close() })
		if err := cl.Login(user, pwHex); err != nil {
			t.Fatalf("Login %s: %v", user, err)
		}
		return cl
	}
	send := func(cl *gorri.Client, q *gorri.Query) *gorri.Response {
		t.Helper()
		r, err := cl.SendQuery(q)
		if err != nil || r == nil {
			t.Fatalf("%s: %v", q.Action(), err)
		}
		return r
	}
	ok := func(r *gorri.Response) *gorri.Response {
		t.Helper()
		if !r.IsSuccessful() {
			t.Fatalf("expected success: %s", r.String())
		}
		return r
	}

	const (
		accA = 1000042
		accB = 1000043
		dom  = "example.de"
	)
	ns := []string{"ns1.example.net", "ns2.example.net"}
	a, b := login("DENIC-1000042"), login("DENIC-1000043")
	person := func(code string) gorri.DenicHandle {
		return gorri.NewDenicHandle(accA, code)
	}
	cd := gorri.ContactData{Type: gorri.ContactTypePerson, Name: "Max Mustermann", Address: "Street 1", PostalCode: "12345",
		City: "Berlin", CountryCode: "DE", EMail: []string{"test@example.de"}}
	ha, hb := person("P1"), gorri.NewDenicHandle(accB, "P1")
	ok(send(a, gorri.NewCreateContactQuery(ha, cd)))
	ok(send(b, gorri.NewCreateContactQuery(hb, cd)))

	ok(send(a, gorri.NewCreateDomainQuery(dom, gorri.DomainData{HolderHandles: []gorri.DenicHandle{ha}, NameServers: ns})))
	if st := ok(send(a, gorri.NewCheckDomainQuery(dom))).FirstField("Status"); st != "connect" {
		t.Fatalf("status = %q", st)
	}
	ok(send(a, gorri.NewInfoDomainQuery(dom)))

	// AuthInfo1 -> CHPROV by RegAcc B.
	ok(send(a, gorri.NewCreateAuthInfo1Query(dom, "plain", time.Now().UTC().AddDate(0, 0, 3))))
	ok(send(b, gorri.NewChangeProviderQuery(dom, "plain", gorri.DomainData{HolderHandles: []gorri.DenicHandle{hb}, NameServers: ns})))

	// AuthInfo2 (fixed under denic-test) read back through the admin API -> CHPROV back to A.
	ok(send(b, gorri.NewCreateAuthInfo2Query(dom)))
	ai, err := c.AuthInfo2(ctx, dom)
	if err != nil {
		t.Fatalf("AuthInfo2: %v", err)
	}
	if ai.Code != "secret" {
		t.Fatalf("AuthInfo2 code = %q, want secret under denic-test", ai.Code)
	}
	ok(send(a, gorri.NewChangeProviderQuery(dom, ai.Code, gorri.DomainData{HolderHandles: []gorri.DenicHandle{ha}, NameServers: ns})))

	// TRANSIT, queue, DNSKEY.
	ok(send(a, gorri.NewTransitDomainQuery(dom, false)))
	q := ok(send(b, gorri.NewQueueReadQuery("")))
	if q.FirstField("Msgid") == "" {
		t.Fatalf("expected a queue message for RegAcc B: %s", q.String())
	}
	ok(send(b, gorri.NewQueueDeleteQuery(q.FirstField("Msgid"), "")))

	fields := gorri.NewQueryFieldList()
	gorri.PutDomainToQueryFields(&fields, "dnskey.de")
	(&gorri.DomainData{HolderHandles: []gorri.DenicHandle{ha}, NameServers: ns}).PutToQueryFields(&fields)
	fields.Add("dnskey", "257 3 8 "+base64.StdEncoding.EncodeToString([]byte(strings.Repeat("k", 128))))
	ok(send(a, gorri.NewQuery(gorri.LatestVersion, gorri.ActionCreate, fields, nil)))

	// Metrics and latency.
	m, err := c.Metrics(ctx)
	if err != nil || !strings.Contains(string(m), "rri_mock_commands_total") {
		t.Fatalf("Metrics: %v\n%s", err, m)
	}
	lat, err := c.Latency(ctx)
	if err != nil || len(lat.Series) == 0 {
		t.Fatalf("Latency: %v %+v", err, lat)
	}

	// Reset empties the registry.
	if err := c.Reset(ctx); err != nil {
		t.Fatalf("Reset: %v", err)
	}
	st, err := c.RegistryState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(st), dom) {
		t.Fatalf("registry still holds %s after reset: %s", dom, st)
	}
}
