//go:build unit

package eppsim

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/internal/eppsim/store"
)

func pollServer(t *testing.T, piggyback bool, texts ...string) (*Server, string) {
	t.Helper()
	cfg := fixedCfg(t)
	cfg.PollPiggyback = piggyback
	s := New(cfg)
	for _, txt := range texts {
		_, err := s.global.Enqueue("u", store.Message{Text: txt})
		require.NoError(t, err)
	}
	return s, startServer(t, s)
}

func loggedIn(t *testing.T, addr string) (struct{}, func(string) string) {
	t.Helper()
	conn := dialServer(t, addr)
	require.Contains(t, roundTrip(t, conn, loginFrame("L-1")), `code="1000"`)
	return struct{}{}, func(req string) string { return roundTrip(t, conn, req) }
}

func TestPollQueueWire(t *testing.T) {
	_, addr := pollServer(t, false, "Hello.", "Second")
	_, rt := loggedIn(t, addr)
	want := `<msgQ count="2" id="1"><qDate>2026-01-15T10:00:00Z</qDate><msg>Hello.</msg></msgQ>`
	got := rt(eppCmd(`<poll op="req"/>`, "P-1"))
	assert.Contains(t, got, `code="1301"`)
	assert.Contains(t, got, want)
	assert.Contains(t, rt(eppCmd(`<poll op="req"/>`, "P-2")), want)
}

func TestPollAckWire(t *testing.T) {
	_, addr := pollServer(t, false, "a", "b")
	_, rt := loggedIn(t, addr)
	got := rt(eppCmd(`<poll op="ack" msgID="2"/>`, "A-1"))
	assert.Contains(t, got, `code="2303"`)
	assert.Contains(t, got, `<epp:undef>2</epp:undef>`)
	got = rt(eppCmd(`<poll op="ack" msgID="1"/>`, "A-2"))
	assert.Contains(t, got, `code="1000"`)
	assert.Contains(t, got, `<msgQ count="1" id="1"/>`)
	assert.Contains(t, rt(eppCmd(`<poll op="ack" msgID="2"/>`, "A-3")), `<msgQ count="0" id="2"/>`)
	got = rt(eppCmd(`<poll op="req"/>`, "A-4"))
	assert.Contains(t, got, `code="1300"`)
	assert.NotContains(t, got, "<msgQ")
	assert.Contains(t, rt(eppCmd(`<poll op="ack"/>`, "A-5")), `code="2003"`)
}

func TestPollTrnDataWire(t *testing.T) {
	s, addr := pollServer(t, false)
	d := func(s string) time.Time {
		ts, err := time.Parse(time.RFC3339, s)
		require.NoError(t, err)
		return ts
	}
	_, err := s.global.Enqueue("u", store.Message{Text: "Transfer requested.", Transfer: &store.TransferView{
		Name: "a.example", Status: "pending", ReID: "b", AcID: "u",
		ReDate: d("2026-01-15T10:00:00Z"), AcDate: d("2026-01-20T10:00:00Z"), ExDate: d("2027-01-15T10:00:00Z"),
	}})
	require.NoError(t, err)
	_, rt := loggedIn(t, addr)
	got := rt(eppCmd(`<poll op="req"/>`, "T-1"))
	assert.Contains(t, got, `<resData><domain:trnData xmlns:domain="urn:ietf:params:xml:ns:domain-1.0"><domain:name>a.example</domain:name><domain:trStatus>pending</domain:trStatus><domain:reID>b</domain:reID><domain:reDate>2026-01-15T10:00:00Z</domain:reDate><domain:acID>u</domain:acID><domain:acDate>2026-01-20T10:00:00Z</domain:acDate><domain:exDate>2027-01-15T10:00:00Z</domain:exDate></domain:trnData></resData>`)
}

func TestPollRawResDataWire(t *testing.T) {
	s, addr := pollServer(t, false)
	_, err := s.global.Enqueue("u", store.Message{Text: "A & B", ResData: "<x:y/>"})
	require.NoError(t, err)
	_, rt := loggedIn(t, addr)
	got := rt(eppCmd(`<poll op="req"/>`, "R-1"))
	assert.Contains(t, got, `<resData><x:y/></resData>`)
	assert.Contains(t, got, `<msg>A &amp; B</msg>`)
}

func TestPiggybackWire(t *testing.T) {
	_, addr := pollServer(t, true, "a", "b")
	conn := dialServer(t, addr)
	assert.NotContains(t, roundTrip(t, conn, loginFrame("L-1")), "<msgQ")
	rt := func(r string) string { return roundTrip(t, conn, r) }

	assert.Contains(t, rt(domCheck("a.example", "C-1")), `</result><msgQ count="2" id="1"/>`)
	assert.Contains(t, rt(eppCmd(`<foo/>`, "C-2")), `<msgQ count="2" id="1"/>`)
	got := rt(eppCmd(`<poll op="req"/>`, "C-3"))
	assert.Contains(t, got, `<qDate>`)
	assert.NotContains(t, got, `<msgQ count="2" id="1"/>`)
	assert.Contains(t, rt(eppCmd(`<poll op="ack" msgID="9"/>`, "C-4")), `<msgQ count="2" id="1"/>`)
	rt(eppCmd(`<poll op="ack" msgID="1"/>`, "C-5"))
	rt(eppCmd(`<poll op="ack" msgID="2"/>`, "C-6"))
	assert.NotContains(t, rt(domCheck("a.example", "C-7")), "<msgQ")
	assert.NotContains(t, rt(logoutFrame("C-8")), "<msgQ")
}

func TestPiggybackExclusionsWire(t *testing.T) {
	_, addr := pollServer(t, true, "a")
	c := dialServerRaw(t, addr)
	assert.NotContains(t, c, "<msgQ")
	conn := dialServer(t, addr)
	assert.NotContains(t, roundTrip(t, conn, helloFrame()), "<msgQ")
	require.Contains(t, roundTrip(t, conn, loginFrame("L-1")), `code="1000"`)
	assert.NotContains(t, roundTrip(t, conn, logoutFrame("O-1")), "<msgQ")
}

func TestPiggybackOffWire(t *testing.T) {
	_, addr := pollServer(t, false, "a", "b")
	_, rt := loggedIn(t, addr)
	assert.NotContains(t, rt(domCheck("a.example", "C-1")), "<msgQ")
}
