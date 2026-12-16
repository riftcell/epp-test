//go:build unit

package eppsim

import (
	"regexp"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var domainPWRe = regexp.MustCompile(`<domain:pw>([^<]+)</domain:pw>`)

// transferFixture starts a server and logs reg-a in, creating example.com with authInfo pw-ex and a subordinate host.
func transferFixture(t *testing.T, cfg Config) (*Server, string, func(id string) func(string) string) {
	t.Helper()
	s := New(cfg)
	addr := startServer(t, s)
	conn := func(id string) func(string) string {
		c := connAs(t, addr, id)
		return func(req string) string { return roundTrip(t, c, req) }
	}
	return s, addr, conn
}

func seedExample(t *testing.T, a func(string) string) {
	t.Helper()
	got := a(validContact(testRegistrant, "RC-0"))
	require.Contains(t, got, `code="1000"`)
	require.Contains(t, a(domCreatePW("example.com", "pw-ex", "C-1")), `code="1000"`)
	require.Contains(t, a(hostCreate("ns1.example.com", "H-1", "192.0.2.1")), `code="1000"`)
}

func TestTransferLifecycleWire(t *testing.T) {
	_, _, conn := transferFixture(t, fixedCfg(t))
	a, b := conn("reg-a"), conn("reg-b")
	seedExample(t, a)

	assert.Contains(t, b(domTransfer("example.com", "request", "", "", "", "X-1")), `code="2003"`)
	assert.Contains(t, b(domTransfer("example.com", "request", "bad", "", "", "X-2")), `code="2202"`)
	assert.Contains(t, a(domTransfer("example.com", "request", "pw-ex", "", "", "X-3")), `code="2106"`)

	got := b(domTransfer("example.com", "request", "pw-ex", "2", "y", "X-4"))
	assert.Contains(t, got, `code="1001"`)
	assert.Contains(t, got, `<domain:trStatus>pending</domain:trStatus><domain:reID>reg-b</domain:reID>`)

	assert.Contains(t, b(domTransfer("example.com", "request", "pw-ex", "", "", "X-5")), `code="2300"`)
	assert.Contains(t, a(domUpdate("example.com", `<domain:add><domain:status s="clientHold"/></domain:add>`, "U-1")), `code="2304"`)
	assert.Contains(t, a(domRenew("example.com", "2027-01-15", "1", "y", "R-1")), `code="2304"`)
	assert.Contains(t, a(domDelete("example.com", "D-1")), `code="2304"`)

	info := a(domInfo("example.com", "", "", "I-1"))
	assert.Contains(t, info, `<domain:status s="pendingTransfer"/>`)
	assert.NotContains(t, info, `s="ok"`)

	assert.Contains(t, b(domTransfer("example.com", "approve", "", "", "", "X-6")), `code="2201"`)
	got = a(domTransfer("example.com", "approve", "", "", "", "X-7"))
	assert.Contains(t, got, `code="1000"`)
	assert.Contains(t, got, `<domain:trStatus>clientApproved</domain:trStatus>`)

	info = b(domInfo("example.com", "", "", "I-2"))
	assert.Contains(t, info, `<domain:clID>reg-b</domain:clID>`)
	assert.Contains(t, info, `<domain:exDate>2029-01-15T10:00:00Z</domain:exDate><domain:trDate>2026-01-15T10:00:00Z</domain:trDate>`)
	m := domainPWRe.FindStringSubmatch(info)
	require.NotNil(t, m, info)
	assert.NotEqual(t, "pw-ex", m[1])
	assert.Contains(t, a(domInfo("example.com", "", "pw-ex", "I-3")), `code="2202"`)
	assert.Contains(t, b(hostInfo("ns1.example.com", "HI-1")), `<host:clID>reg-b</host:clID>`)

	// Poll queues of both registrars.
	for _, who := range []func(string) string{a, b} {
		got := who(pollFrame("req", "", "P-1"))
		assert.Contains(t, got, `code="1301"`)
		assert.Contains(t, got, `<msg>Transfer requested.</msg>`)
		id := regexp.MustCompile(`<msgQ count="\d+" id="([^"]+)"`).FindStringSubmatch(got)
		require.NotNil(t, id, got)
		assert.Contains(t, who(pollFrame("ack", id[1], "P-2")), `code="1000"`)
		got = who(pollFrame("req", "", "P-3"))
		assert.Contains(t, got, `<msg>Transfer approved.</msg>`)
	}
}

func TestTransferRejectCancelWire(t *testing.T) {
	_, _, conn := transferFixture(t, fixedCfg(t))
	a, b, c := conn("reg-a"), conn("reg-b"), conn("reg-c")
	seedExample(t, a)

	assert.Contains(t, b(domTransfer("example.com", "request", "pw-ex", "", "", "X-1")), `code="1001"`)
	got := a(domTransfer("example.com", "reject", "", "", "", "X-2"))
	assert.Contains(t, got, `code="1000"`)
	assert.Contains(t, got, `<domain:trStatus>clientRejected</domain:trStatus>`)
	assert.Contains(t, a(domInfo("example.com", "", "", "I-1")), `<domain:clID>reg-a</domain:clID>`)

	assert.Contains(t, b(domTransfer("example.com", "request", "pw-ex", "", "", "X-3")), `code="1001"`)
	assert.Contains(t, a(domTransfer("example.com", "cancel", "", "", "", "X-4")), `code="2201"`)
	got = b(domTransfer("example.com", "cancel", "", "", "", "X-5"))
	assert.Contains(t, got, `code="1000"`)
	assert.Contains(t, got, `<domain:trStatus>clientCancelled</domain:trStatus>`)
	assert.Contains(t, a(domTransfer("example.com", "approve", "", "", "", "X-6")), `code="2301"`)
	assert.Contains(t, c(domTransfer("example.com", "query", "", "", "", "X-7")), `code="2201"`)
	assert.Contains(t, b(domTransfer("example.com", "query", "", "", "", "X-8")), `<domain:trStatus>clientCancelled</domain:trStatus>`)

	require.Contains(t, a(domCreatePW("fresh.example", "pw", "C-2")), `code="1000"`)
	assert.Contains(t, a(domTransfer("fresh.example", "query", "", "", "", "X-9")), `code="2301"`)
}

func TestTransferAutoApproveWire(t *testing.T) {
	cfg := fixedCfg(t)
	cfg.TransferWindow = 15 * time.Second
	s, _, conn := transferFixture(t, cfg)
	a, b := conn("reg-a"), conn("reg-b")
	seedExample(t, a)

	assert.Contains(t, b(domTransfer("example.com", "request", "pw-ex", "", "", "X-1")), `code="1001"`)
	s.Clock().Advance(14 * time.Second)
	assert.Contains(t, b(domTransfer("example.com", "query", "", "", "", "X-2")), `<domain:trStatus>pending</domain:trStatus>`)
	s.Clock().Advance(time.Second)
	got := b(domTransfer("example.com", "query", "", "", "", "X-3"))
	assert.Contains(t, got, `<domain:trStatus>serverApproved</domain:trStatus>`)
	assert.Contains(t, got, `<domain:acDate>2026-01-15T10:00:15Z</domain:acDate>`)

	got = a(pollFrame("req", "", "P-1"))
	assert.Contains(t, got, `<msg>Transfer requested.</msg>`)
	id := regexp.MustCompile(`<msgQ count="\d+" id="([^"]+)"`).FindStringSubmatch(got)
	require.NotNil(t, id, got)
	require.Contains(t, a(pollFrame("ack", id[1], "P-2")), `code="1000"`)
	got = a(pollFrame("req", "", "P-3"))
	assert.Contains(t, got, `<msg>Transfer auto-approved.</msg>`)
	assert.Contains(t, got, `<qDate>2026-01-15T10:00:15Z</qDate>`)
}

func TestTransferWindowZeroWire(t *testing.T) {
	s, _, conn := transferFixture(t, fixedCfg(t))
	a, b := conn("reg-a"), conn("reg-b")
	seedExample(t, a)
	require.Contains(t, b(domTransfer("example.com", "request", "pw-ex", "", "", "X-1")), `code="1001"`)
	s.Clock().Advance(1000 * time.Hour)
	assert.Contains(t, b(domTransfer("example.com", "query", "", "", "", "X-2")), `<domain:trStatus>pending</domain:trStatus>`)
}

func TestTransferScopeIsolationWire(t *testing.T) {
	cfg := fixedCfg(t)
	cfg.StateScope = ScopeRegistrar
	_, _, conn := transferFixture(t, cfg)
	a, b := conn("reg-a"), conn("reg-b")
	seedExample(t, a)
	assert.Contains(t, b(domTransfer("example.com", "request", "pw-ex", "", "", "X-1")), `code="2303"`)
}

func TestTransferWindowDefaultParity(t *testing.T) {
	// Library zero value: transfer stays pending after 16s.
	s, _, conn := transferFixture(t, fixedCfg(t))
	a, b := conn("reg-a"), conn("reg-b")
	seedExample(t, a)
	require.Contains(t, b(domTransfer("example.com", "request", "pw-ex", "", "", "X-1")), `code="1001"`)
	s.Clock().Advance(16 * time.Second)
	assert.Contains(t, b(domTransfer("example.com", "query", "", "", "", "X-2")), `<domain:trStatus>pending</domain:trStatus>`)

	// Explicit DefaultTransferWindow approves after 15s.
	cfg := fixedCfg(t)
	cfg.TransferWindow = DefaultTransferWindow
	s, _, conn = transferFixture(t, cfg)
	a, b = conn("reg-a"), conn("reg-b")
	seedExample(t, a)
	require.Contains(t, b(domTransfer("example.com", "request", "pw-ex", "", "", "X-3")), `code="1001"`)
	s.Clock().Advance(15 * time.Second)
	assert.Contains(t, b(domTransfer("example.com", "query", "", "", "", "X-4")), `<domain:trStatus>serverApproved</domain:trStatus>`)
}
