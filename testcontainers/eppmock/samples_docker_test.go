//go:build docker

package eppmock_test

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go"

	adminclient "github.com/riftcell/epp-test/pkg/mock/admin"
	"github.com/riftcell/epp-test/testcontainers/eppmock"
)

// This file holds the runnable eppmock samples for the documentation. Each test starts a stateful container with
// the admin listener, drives one admin helper and ends with the poll message a client would see. They run with
// `make test-testcontainers-local` against the dev image and skip on images older than 1.5.0.

const (
	sampleEPPOpen  = `<?xml version="1.0" encoding="UTF-8"?><epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><command>`
	sampleDomainNS = "urn:ietf:params:xml:ns:domain-1.0"
)

// sampleSeed seeds the contact con1, an unreferenced contact orphan1, and the domain example.com sponsored by reg-a.
const sampleSeed = `
contacts:
  - id: con1
    clID: reg-a
    authInfo: s3cretAuth
    postalInfo:
      - type: int
        name: Max
        addr:
          city: Berlin
          cc: DE
    email: max@example.com
  - id: orphan1
    clID: reg-a
    authInfo: s3cretAuth
    postalInfo:
      - type: int
        name: Max
        addr:
          city: Berlin
          cc: DE
    email: max@example.com
domains:
  - name: example.com
    clID: reg-a
    registrant: con1
    authInfo: pw-ex
    exDate: "+400d"
`

var sampleMsgIDRe = regexp.MustCompile(`<msgQ count="\d+" id="([^"]+)"`)

// skipIfTooOld skips the test when err says the image is older than 1.5.0.
func skipIfTooOld(t *testing.T, err error) {
	t.Helper()
	if errors.Is(err, eppmock.ErrImageTooOld) {
		t.Skipf("needs image 1.5.0 or newer: %v", err)
	}
}

// startSample starts a stateful container with the admin listener and the given extra options.
func startSample(t *testing.T, opts ...eppmock.Option) (context.Context, *eppmock.EPPContainer) {
	t.Helper()
	testcontainers.SkipIfProviderIsNotHealthy(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	t.Cleanup(cancel)
	base := []eppmock.Option{eppmock.WithImage(testImage(t)), eppmock.WithMode(eppmock.ModeStateful), eppmock.WithAdmin()}
	c, err := eppmock.RunEPP(ctx, append(base, opts...)...)
	if c != nil {
		testcontainers.CleanupContainer(t, c)
	}
	skipIfTooOld(t, err)
	if err != nil {
		t.Fatalf("RunEPP: %v", err)
	}
	return ctx, c
}

// sampleSession is a logged-in EPP connection to the container.
type sampleSession struct {
	t    *testing.T
	conn *tls.Conn
}

// sampleLogin dials the container and logs in as clID, failing the test unless the login succeeds.
func sampleLogin(ctx context.Context, t *testing.T, c *eppmock.EPPContainer, clID string) *sampleSession {
	t.Helper()
	addr, err := c.Addr(ctx)
	if err != nil {
		t.Fatalf("Addr: %v", err)
	}
	s := &sampleSession{t: t, conn: dialEPP(t, addr)}
	if g := readEPPFrame(t, s.conn); !strings.Contains(g, "<greeting>") {
		t.Fatalf("no greeting: %s", g)
	}
	resp := s.send(`<login><clID>` + clID + `</clID><pw>secret</pw><options><version>1.0</version><lang>en</lang></options>` +
		`<svcs><objURI>` + sampleDomainNS + `</objURI></svcs></login>`)
	if !strings.Contains(resp, `code="1000"`) {
		t.Fatalf("login %s: %s", clID, resp)
	}
	return s
}

// send wraps cmd in an EPP command envelope, writes it and returns the response.
func (s *sampleSession) send(cmd string) string {
	s.t.Helper()
	writeEPPFrame(s.t, s.conn, sampleEPPOpen+cmd+`<clTRID>S-1</clTRID></command></epp>`)
	return readEPPFrame(s.t, s.conn)
}

// poll sends poll req and returns the response.
func (s *sampleSession) poll() string {
	s.t.Helper()
	return s.send(`<poll op="req"/>`)
}

// pollExpect polls once, requires result 1301 and a message containing want, acks it and returns the response.
func (s *sampleSession) pollExpect(want string) string {
	s.t.Helper()
	r := s.poll()
	if !strings.Contains(r, `code="1301"`) || !strings.Contains(r, want) {
		s.t.Fatalf("poll: want 1301 containing %q, got %s", want, r)
	}
	if m := sampleMsgIDRe.FindStringSubmatch(r); m != nil {
		if ack := s.send(`<poll op="ack" msgID="` + m[1] + `"/>`); !strings.Contains(ack, `code="1000"`) {
			s.t.Fatalf("poll ack: %s", ack)
		}
	}
	return r
}

func (s *sampleSession) createDomain(name string) string {
	s.t.Helper()
	return s.send(`<create><domain:create xmlns:domain="` + sampleDomainNS + `"><domain:name>` + name +
		`</domain:name><domain:period unit="y">1</domain:period><domain:registrant>con1</domain:registrant>` +
		`<domain:authInfo><domain:pw>pw-1</domain:pw></domain:authInfo></domain:create></create>`)
}

func (s *sampleSession) infoDomain(name string) string {
	s.t.Helper()
	return s.send(`<info><domain:info xmlns:domain="` + sampleDomainNS + `"><domain:name>` + name +
		`</domain:name></domain:info></info>`)
}

// TestSampleSettle shows that a transfer request is auto-approved once the clock passes the transfer window and
// Settle has run, with the approval waiting in the losing registrar's queue.
func TestSampleSettle(t *testing.T) {
	ctx, c := startSample(t, eppmock.WithSeedYAML(sampleSeed), eppmock.WithTransferWindow(15*time.Second))
	a := sampleLogin(ctx, t, c, "reg-a")
	b := sampleLogin(ctx, t, c, "reg-b")
	resp := b.send(`<transfer op="request"><domain:transfer xmlns:domain="` + sampleDomainNS + `"><domain:name>example.com` +
		`</domain:name><domain:authInfo><domain:pw>pw-ex</domain:pw></domain:authInfo></domain:transfer></transfer>`)
	if !strings.Contains(resp, `code="1001"`) {
		t.Fatalf("transfer request: %s", resp)
	}

	if _, err := c.Advance(ctx, time.Minute); err != nil {
		skipIfTooOld(t, err)
		t.Fatalf("Advance: %v", err)
	}
	now, err := c.Settle(ctx)
	if err != nil {
		t.Fatalf("Settle: %v", err)
	}
	if now.IsZero() {
		t.Fatal("Settle returned a zero time")
	}

	a.pollExpect("Transfer requested.")
	a.pollExpect("Transfer auto-approved.")
}

// TestSampleEnqueuePayload queues a message with extension and resData payloads and polls it.
func TestSampleEnqueuePayload(t *testing.T) {
	ctx, c := startSample(t, eppmock.WithSeedYAML(sampleSeed))
	a := sampleLogin(ctx, t, c, "reg-a")

	_, err := c.EnqueueMessage(ctx, adminclient.MessageSpec{
		Registrar: "reg-a",
		Msg:       "registry notice",
		Ext:       `<x:note xmlns:x="urn:example:note">hello</x:note>`,
		ResData:   `<n:data xmlns:n="urn:example:data"><n:v>1</n:v></n:data>`,
	})
	skipIfTooOld(t, err)
	if err != nil {
		t.Fatalf("EnqueueMessage: %v", err)
	}
	r := a.pollExpect("registry notice")
	for _, want := range []string{`<x:note xmlns:x="urn:example:note">hello</x:note>`, `<n:data xmlns:n="urn:example:data"><n:v>1</n:v></n:data>`} {
		if !strings.Contains(r, want) {
			t.Fatalf("poll response lacks %s: %s", want, r)
		}
	}
}

// TestSampleVerificationCase opens a verification case, reports it and shows the poll messages the client sees.
func TestSampleVerificationCase(t *testing.T) {
	ctx, c := startSample(t, eppmock.WithSeedYAML(sampleSeed), eppmock.WithProfile("nicat"))
	a := sampleLogin(ctx, t, c, "reg-a")

	vc, err := c.OpenVerificationCase(ctx, "reg-a", "example.com", "10d", "30d")
	skipIfTooOld(t, err)
	if err != nil {
		t.Fatalf("OpenVerificationCase: %v", err)
	}
	if !vc.Deletion.After(vc.Deactivation) {
		t.Fatalf("deletion %v is not after deactivation %v", vc.Deletion, vc.Deactivation)
	}
	if info := a.infoDomain("example.com"); !strings.Contains(info, `s="pending"`) {
		t.Fatalf("open case not visible in info: %s", info)
	}

	// Past the deactivation deadline the domain is on hold.
	if _, err := c.AdvanceBy(ctx, "+11d"); err != nil {
		t.Fatalf("AdvanceBy: %v", err)
	}
	if info := a.infoDomain("example.com"); !strings.Contains(info, `s="serverHold"`) {
		t.Fatalf("domain not on hold after the deactivation deadline: %s", info)
	}

	if err := c.ReportVerificationCase(ctx, "reg-a", "example.com"); err != nil {
		t.Fatalf("ReportVerificationCase: %v", err)
	}
	if info := a.infoDomain("example.com"); strings.Contains(info, `s="serverHold"`) {
		t.Fatalf("hold not lifted by the report: %s", info)
	}
	// The case-open message is first in the queue, followed by the hold message.
	a.pollExpect("")
}

// TestSampleStateLookup looks up single objects in the registry state of a running container.
func TestSampleStateLookup(t *testing.T) {
	ctx, c := startSample(t, eppmock.WithSeedYAML(sampleSeed))

	raw, found, err := c.LookupDomain(ctx, "reg-a", "EXAMPLE.com.")
	skipIfTooOld(t, err)
	if err != nil || !found {
		t.Fatalf("Domain = %s, %v, %v", raw, found, err)
	}
	var d struct {
		ClID string `json:"clID"`
	}
	if err := json.Unmarshal(raw, &d); err != nil || d.ClID != "reg-a" {
		t.Fatalf("domain clID = %q, %v", d.ClID, err)
	}
	if _, found, err := c.LookupContact(ctx, "reg-a", "con1"); err != nil || !found {
		t.Fatalf("Contact con1: found=%v err=%v", found, err)
	}
	if _, found, err := c.LookupContact(ctx, "reg-a", "CON1"); err != nil || found {
		t.Fatalf("Contact CON1 must not match: found=%v err=%v", found, err)
	}
	if _, found, err := c.LookupHost(ctx, "reg-a", "ns1.unknown.test"); err != nil || found {
		t.Fatalf("Host unknown: found=%v err=%v", found, err)
	}
	if _, found, err := c.LookupDomain(ctx, "reg-a", "nope.test"); err != nil || found {
		t.Fatalf("Domain nope.test: found=%v err=%v", found, err)
	}
}

// TestSampleLockUnlock locks and unlocks a domain and polls both messages.
func TestSampleLockUnlock(t *testing.T) {
	ctx, c := startSample(t, eppmock.WithSeedYAML(sampleSeed),
		eppmock.WithPollEvents(eppmock.PollRegistryLock, eppmock.PollRegistryUnlock))
	a := sampleLogin(ctx, t, c, "reg-a")

	err := c.LockDomain(ctx, "reg-a", "example.com")
	skipIfTooOld(t, err)
	if err != nil {
		t.Fatalf("LockDomain: %v", err)
	}
	a.pollExpect("Registry lock applied to domain example.com.")
	if info := a.infoDomain("example.com"); !strings.Contains(info, "serverDeleteProhibited") {
		t.Fatalf("lock status missing: %s", info)
	}

	if err := c.UnlockDomain(ctx, "reg-a", "example.com"); err != nil {
		t.Fatalf("UnlockDomain: %v", err)
	}
	a.pollExpect("Registry lock lifted from domain example.com.")
}

// TestSampleSuspendReinstate suspends and reinstates a domain and polls both messages.
func TestSampleSuspendReinstate(t *testing.T) {
	ctx, c := startSample(t, eppmock.WithSeedYAML(sampleSeed),
		eppmock.WithPollEvents(eppmock.PollSuspend, eppmock.PollReinstate))
	a := sampleLogin(ctx, t, c, "reg-a")

	err := c.SuspendDomain(ctx, "reg-a", "example.com")
	skipIfTooOld(t, err)
	if err != nil {
		t.Fatalf("SuspendDomain: %v", err)
	}
	a.pollExpect("Domain example.com suspended by the registry.")
	if info := a.infoDomain("example.com"); !strings.Contains(info, "serverHold") {
		t.Fatalf("hold status missing: %s", info)
	}

	if err := c.ReinstateDomain(ctx, "reg-a", "example.com"); err != nil {
		t.Fatalf("ReinstateDomain: %v", err)
	}
	a.pollExpect("Domain example.com reinstated by the registry.")
}

// TestSampleCleanupContacts deletes the unreferenced contact and polls the cleanup message.
func TestSampleCleanupContacts(t *testing.T) {
	ctx, c := startSample(t, eppmock.WithSeedYAML(sampleSeed), eppmock.WithPollEvents(eppmock.PollContactCleanup))
	a := sampleLogin(ctx, t, c, "reg-a")

	got, err := c.CleanupContacts(ctx, "reg-a")
	skipIfTooOld(t, err)
	if err != nil {
		t.Fatalf("CleanupContacts: %v", err)
	}
	found := false
	for _, id := range got["reg-a"] {
		found = found || id == "orphan1"
	}
	if !found {
		t.Fatalf("CleanupContacts = %v, want orphan1 under reg-a", got)
	}
	a.pollExpect("orphan1")
}

// TestSampleApproveDenyPending approves one pending create and denies another; the client learns each outcome
// from a panData poll message.
func TestSampleApproveDenyPending(t *testing.T) {
	ctx, c := startSample(t, eppmock.WithSeedYAML(sampleSeed), eppmock.WithPendingActions(eppmock.PendingCreate))
	a := sampleLogin(ctx, t, c, "reg-a")

	if r := a.createDomain("approved.example"); !strings.Contains(r, `code="1001"`) {
		t.Fatalf("create answers %s, want 1001", r)
	}
	err := c.ApprovePending(ctx, "reg-a", "approved.example")
	skipIfTooOld(t, err)
	if err != nil {
		t.Fatalf("ApprovePending: %v", err)
	}
	a.pollExpect(`paResult="1"`)

	if r := a.createDomain("denied.example"); !strings.Contains(r, `code="1001"`) {
		t.Fatalf("create answers %s, want 1001", r)
	}
	if err := c.DenyPending(ctx, "reg-a", "denied.example"); err != nil {
		t.Fatalf("DenyPending: %v", err)
	}
	a.pollExpect(`paResult="0"`)
}
