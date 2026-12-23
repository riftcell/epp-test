//go:build unit

package eppsim

import (
	"regexp"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func conTransfer(id, op, pw, clTRID string) string {
	body := "<contact:id>" + id + "</contact:id>"
	if pw != "" {
		body += "<contact:authInfo><contact:pw>" + pw + "</contact:pw></contact:authInfo>"
	}
	return eppCmd(`<transfer op="`+op+`"><contact:transfer xmlns:contact="`+conNS+`">`+body+"</contact:transfer></transfer>", clTRID)
}

func ctCfg(t *testing.T) Config {
	cfg := fixedCfg(t)
	cfg.ContactTransfer = true
	return cfg
}

// seedContact creates contact "ct-1" (authInfo s3cret-pw) as reg-a plus a domain registered to it.
func seedContact(t *testing.T, a func(string) string) {
	t.Helper()
	require.Contains(t, a(validContact(testRegistrant, "RC-0")), `code="1000"`)
	require.Contains(t, a(validContact("ct-1", "RC-1")), `code="1000"`)
	require.Contains(t, a(objCmd("domain", "create", "<domain:name>linked.example</domain:name><domain:registrant>ct-1</domain:registrant>", "DC-1")), `code="1000"`)
}

func TestContactTransferFlowsWire(t *testing.T) {
	_, _, conn := transferFixture(t, ctCfg(t))
	a, b := conn("reg-a"), conn("reg-b")
	seedContact(t, a)

	assert.Contains(t, b(conTransfer("ct-1", "request", "", "X-1")), `code="2003"`)
	assert.Contains(t, b(conTransfer("ct-1", "request", "bad", "X-2")), `code="2202"`)
	assert.Contains(t, a(conTransfer("ct-1", "request", "s3cret-pw", "X-3")), `code="2106"`)
	assert.Contains(t, b(conTransfer("nope-1", "request", "s3cret-pw", "X-4")), `code="2303"`)

	got := b(conTransfer("ct-1", "request", "s3cret-pw", "X-5"))
	assert.Contains(t, got, `code="1001"`)
	assert.Contains(t, got, `<contact:trnData xmlns:contact="urn:ietf:params:xml:ns:contact-1.0"><contact:id>ct-1</contact:id><contact:trStatus>pending</contact:trStatus><contact:reID>reg-b</contact:reID>`)
	assert.Contains(t, b(conTransfer("ct-1", "request", "s3cret-pw", "X-6")), `code="2300"`)
	assert.Contains(t, a(conTransfer("ct-1", "query", "", "Q-1")), `<contact:trStatus>pending</contact:trStatus>`)

	assert.Contains(t, b(conTransfer("ct-1", "approve", "", "X-7")), `code="2201"`)
	got = a(conTransfer("ct-1", "approve", "", "X-8"))
	assert.Contains(t, got, `code="1000"`)
	assert.Contains(t, got, `<contact:trStatus>clientApproved</contact:trStatus>`)

	info := b(contactInfo("ct-1", "", "I-1"))
	assert.Contains(t, info, `<contact:clID>reg-b</contact:clID>`)
	assert.Regexp(t, regexp.MustCompile(`</contact:crDate><contact:trDate>[^<]+</contact:trDate><contact:authInfo>`), info)
	assert.NotContains(t, info, "s3cret-pw")
	assert.Contains(t, a(contactInfo("ct-1", "s3cret-pw", "I-2")), `code="2202"`)
	// The linked domain stays with reg-a.
	assert.Contains(t, a(domInfo("linked.example", "", "", "DI-1")), `<domain:clID>reg-a</domain:clID>`)
	assert.Contains(t, b(domInfo("linked.example", "", "", "DI-2")), `<domain:clID>reg-a</domain:clID>`)

	for _, who := range []func(string) string{a, b} {
		got := who(pollFrame("req", "", "P-1"))
		assert.Contains(t, got, `<msg>Transfer requested.</msg>`)
		assert.Contains(t, got, `<contact:trnData`)
		assert.Contains(t, got, `<contact:id>ct-1</contact:id>`)
	}
}

func TestContactTransferRejectCancelQueryWire(t *testing.T) {
	_, _, conn := transferFixture(t, ctCfg(t))
	a, b := conn("reg-a"), conn("reg-b")
	seedContact(t, a)

	assert.Contains(t, a(conTransfer("ct-1", "reject", "", "R-0")), `code="2301"`)
	assert.Contains(t, b(conTransfer("ct-1", "request", "s3cret-pw", "R-1")), `code="1001"`)
	assert.Contains(t, b(conTransfer("ct-1", "reject", "", "R-2")), `code="2201"`)
	got := a(conTransfer("ct-1", "reject", "", "R-3"))
	assert.Contains(t, got, `code="1000"`)
	assert.Contains(t, got, `<contact:trStatus>clientRejected</contact:trStatus>`)
	assert.NotContains(t, a(contactInfo("ct-1", "", "I-1")), "trDate")

	assert.Contains(t, b(conTransfer("ct-1", "request", "s3cret-pw", "C-1")), `code="1001"`)
	assert.Contains(t, a(conTransfer("ct-1", "cancel", "", "C-2")), `code="2201"`)
	got = b(conTransfer("ct-1", "cancel", "", "C-3"))
	assert.Contains(t, got, `<contact:trStatus>clientCancelled</contact:trStatus>`)
	assert.Contains(t, b(conTransfer("ct-1", "query", "", "Q-1")), `<contact:trStatus>clientCancelled</contact:trStatus>`)
	assert.Contains(t, conn("reg-c")(conTransfer("ct-1", "query", "", "Q-2")), `code="2201"`)
}

func TestContactTransferAutoApproveWire(t *testing.T) {
	cfg := ctCfg(t)
	cfg.TransferWindow = 15 * time.Second
	s, _, conn := transferFixture(t, cfg)
	a, b := conn("reg-a"), conn("reg-b")
	seedContact(t, a)
	require.Contains(t, b(conTransfer("ct-1", "request", "s3cret-pw", "X-1")), `code="1001"`)
	_, err := s.Advance(time.Minute)
	require.NoError(t, err)
	info := b(contactInfo("ct-1", "", "I-1"))
	assert.Contains(t, info, `<contact:clID>reg-b</contact:clID>`)
	assert.Contains(t, info, `<contact:trDate>2026-01-15T10:00:15Z</contact:trDate>`)
	got := a(conTransfer("ct-1", "query", "", "Q-1"))
	assert.Contains(t, got, `<contact:trStatus>serverApproved</contact:trStatus>`)
	got = b(pollFrame("req", "", "P-1"))
	assert.Contains(t, got, `<msg>Transfer requested.</msg>`)
}

func TestContactTransferDisabledPinWire(t *testing.T) {
	_, _, conn := transferFixture(t, fixedCfg(t))
	a := conn("reg-a")
	require.Contains(t, a(validContact(testRegistrant, "RC-0")), `code="1000"`)
	got := a(conTransfer(testRegistrant, "request", "x", "T-1"))
	assert.Contains(t, got, `code="2101"`)
	assert.Contains(t, got, "<epp:undef>contact:transfer</epp:undef>")
	assert.Contains(t, got, "contact and host transfer are not supported; only domain transfer is implemented")
	assert.NotContains(t, got, "trnData")
}

func TestHostTransferAlways2101Wire(t *testing.T) {
	for _, on := range []bool{false, true} {
		cfg := fixedCfg(t)
		cfg.ContactTransfer = on
		_, _, conn := transferFixture(t, cfg)
		got := conn("reg-a")(objCmd("host", "transfer", "<host:name>ns1.example.com</host:name>", "T-1"))
		assert.Contains(t, got, `code="2101"`)
		assert.Contains(t, got, "<epp:undef>host:transfer</epp:undef>")
	}
}
