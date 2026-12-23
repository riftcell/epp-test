//go:build unit

package eppsim

import (
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var (
	pwExDateRe = regexp.MustCompile(`<domain:exDate>(\d{4}-\d\d-\d\d)T`)
	pwSvTRIDRe = regexp.MustCompile(`<svTRID>([^<]*)</svTRID>`)
)

func pendingOpsCfg(t *testing.T, ops string) Config {
	cfg := fixedCfg(t)
	cfg.PendingActions = ops
	return cfg
}

func infoExDate(t *testing.T, c func(string) string, name string) string {
	t.Helper()
	m := pwExDateRe.FindStringSubmatch(c(domInfo(name, "", "", "IX-1")))
	require.NotNil(t, m)
	return m[1]
}

// TestPendingCreateWire walks RFC 5731 3.3 for create: 1001 with creData, 2304 for transforms, approve and deny.
func TestPendingCreateWire(t *testing.T) {
	s, _, conn := transferFixture(t, pendingOpsCfg(t, "create"))
	a := conn("reg-a")
	require.Contains(t, a(validContact(testRegistrant, "RC-0")), `code="1000"`)

	got := a(domCreatePW("example.com", "pw-ex", "CR-1"))
	require.Contains(t, got, `code="1001"`)
	assert.Contains(t, got, `<domain:creData`)
	sv := pwSvTRIDRe.FindStringSubmatch(got)
	require.NotNil(t, sv)
	assert.Contains(t, a(domInfo("example.com", "", "", "I-1")), `<domain:status s="pendingCreate"/>`)

	assert.Contains(t, a(domUpdate("example.com", `<domain:add><domain:status s="clientHold"/></domain:add>`, "U-1")), `code="2304"`)
	assert.Contains(t, a(domRenew("example.com", "2027-01-15", "1", "y", "R-1")), `code="2304"`)
	assert.Contains(t, a(domDelete("example.com", "D-1")), `code="2304"`)

	// no --poll-events set: panData is still delivered
	require.NoError(t, s.ApprovePending("", "example.com"))
	poll := drainPoll(t, a)
	assert.Contains(t, poll, `<domain:name paResult="1">example.com</domain:name>`)
	m := panTRIDRe.FindStringSubmatch(poll)
	require.NotNil(t, m, poll)
	assert.Equal(t, "CR-1", m[1])
	assert.Equal(t, sv[1], m[2])
	assert.NotContains(t, a(domInfo("example.com", "", "", "I-2")), "pendingCreate")

	// deny variant: the domain is gone
	require.Contains(t, a(domCreatePW("other.com", "pw-o", "CR-2")), `code="1001"`)
	require.NoError(t, s.DenyPending("", "other.com"))
	assert.Contains(t, drainPoll(t, a), `<domain:name paResult="0">other.com</domain:name>`)
	assert.Contains(t, a(domInfo("other.com", "", "", "I-3")), `code="2303"`)
}

func TestPendingRenewUpdateWire(t *testing.T) {
	s, _, conn := transferFixture(t, pendingOpsCfg(t, "renew,update"))
	a := conn("reg-a")
	seedExample(t, a)
	ex := infoExDate(t, a, "example.com")

	got := a(domRenew("example.com", ex, "1", "y", "R-1"))
	require.Contains(t, got, `code="1001"`)
	assert.NotContains(t, got, "renData")
	sv := pwSvTRIDRe.FindStringSubmatch(got)
	assert.Contains(t, a(domRenew("example.com", ex, "1", "y", "R-2")), `code="2304"`)
	assert.Equal(t, ex, infoExDate(t, a, "example.com"))
	require.NoError(t, s.DenyPending("", "example.com"))
	assert.Equal(t, ex, infoExDate(t, a, "example.com"))
	assert.Contains(t, drainPoll(t, a), `paResult="0"`)

	require.Contains(t, a(domRenew("example.com", ex, "1", "y", "R-3")), `code="1001"`)
	require.NoError(t, s.ApprovePending("", "example.com"))
	assert.NotEqual(t, ex, infoExDate(t, a, "example.com"))
	poll := drainPoll(t, a)
	assert.Contains(t, poll, `paResult="1"`)
	m := panTRIDRe.FindStringSubmatch(poll)
	require.NotNil(t, m)
	assert.Equal(t, "R-3", m[1])
	assert.NotEqual(t, sv[1], m[2])

	upd := `<domain:add><domain:status s="clientHold"/></domain:add>`
	got = a(domUpdate("example.com", upd, "U-1"))
	require.Contains(t, got, `code="1001"`)
	assert.Contains(t, a(domInfo("example.com", "", "", "I-1")), `<domain:status s="pendingUpdate"/>`)
	require.NoError(t, s.DenyPending("", "example.com"))
	assert.NotContains(t, a(domInfo("example.com", "", "", "I-2")), "clientHold")
	require.Contains(t, a(domUpdate("example.com", upd, "U-2")), `code="1001"`)
	require.NoError(t, s.ApprovePending("", "example.com"))
	assert.Contains(t, a(domInfo("example.com", "", "", "I-3")), "clientHold")
	assert.Contains(t, drainPoll(t, a), `paResult="1"`)
}

func TestPendingTransferWire(t *testing.T) {
	s, _, conn := transferFixture(t, pendingOpsCfg(t, "transfer"))
	a, b := conn("reg-a"), conn("reg-b")
	seedExample(t, a)

	got := b(domTransfer("example.com", "request", "pw-ex", "", "", "REQ-1"))
	require.Contains(t, got, `code="1001"`)
	assert.Contains(t, a(domTransfer("example.com", "approve", "", "", "", "X-1")), `code="2304"`)

	require.NoError(t, s.ApprovePending("", "example.com"))
	poll := drainPoll(t, b)
	m := panTRIDRe.FindStringSubmatch(poll)
	require.NotNil(t, m, poll)
	assert.Equal(t, "REQ-1", m[1])
	assert.Contains(t, got, "<svTRID>"+m[2]+"</svTRID>")
	assert.Contains(t, a(domTransfer("example.com", "approve", "", "", "", "X-2")), `code="1000"`)

	require.Contains(t, a(domCreatePW("other.com", "pw-o", "C-9")), `code="1000"`)
	require.Contains(t, b(domTransfer("other.com", "request", "pw-o", "", "", "REQ-2")), `code="1001"`)
	require.NoError(t, s.DenyPending("", "other.com"))
	assert.Contains(t, drainPoll(t, b), `<domain:name paResult="0">other.com</domain:name>`)
	assert.Contains(t, a(domInfo("other.com", "", "", "I-1")), `<domain:clID>reg-a</domain:clID>`)
}

// TestPendingRegistrarScopeWire: the requester's own session requests and polls panData; the registrar argument is the requester.
func TestPendingRegistrarScopeWire(t *testing.T) {
	cfg := pendingOpsCfg(t, "create,transfer")
	cfg.StateScope = ScopeRegistrar
	s, _, conn := transferFixture(t, cfg)
	b := conn("reg-b")
	require.Contains(t, b(validContact(testRegistrant, "RC-0")), `code="1000"`)
	got := b(domCreatePW("example.com", "pw-ex", "CR-1"))
	require.Contains(t, got, `code="1001"`)
	require.NoError(t, s.ApprovePending("reg-b", "example.com"))
	m := panTRIDRe.FindStringSubmatch(drainPoll(t, b))
	require.NotNil(t, m)
	assert.Equal(t, "CR-1", m[1])
	assert.Contains(t, got, "<svTRID>"+m[2]+"</svTRID>")
}

// TestPendingOffSvTRIDSequence: with the option unset the mock-N sequence is the plain per-response counter (two logins use mock-1, mock-2).
func TestPendingOffSvTRIDSequence(t *testing.T) {
	_, _, conn := transferFixture(t, fixedCfg(t))
	a, b := conn("reg-a"), conn("reg-b")
	var all string
	for _, f := range []string{
		validContact(testRegistrant, "S-1"),
		domCreatePW("example.com", "pw-ex", "S-2"),
		domRenew("example.com", "", "1", "y", "S-3"),
		domUpdate("example.com", `<domain:chg><domain:authInfo><domain:pw>x</domain:pw></domain:authInfo></domain:chg>`, "S-4"),
	} {
		all += a(f)
	}
	all += b(domTransfer("example.com", "request", "x", "", "", "S-5"))
	var got []string
	for _, m := range pwSvTRIDRe.FindAllStringSubmatch(all, -1) {
		got = append(got, m[1])
	}
	assert.Equal(t, []string{"mock-3", "mock-4", "mock-5", "mock-6", "mock-7"}, got)
}
