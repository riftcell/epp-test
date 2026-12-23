//go:build unit

package eppsim

import (
	"net"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	euridDomExtNS    = "urn:ietf:params:xml:ns:domain-ext-2.4"
	euridDomExtAlias = "http://www.eurid.eu/xml/epp/domain-ext-2.6"
)

func delExt(ns, inner string) string {
	return `<domain-ext:delete xmlns:domain-ext="` + ns + `">` + inner + `</domain-ext:delete>`
}

func schedExt(date string) string {
	return delExt(euridDomExtNS, `<domain-ext:schedule><domain-ext:delDate>`+date+`</domain-ext:delDate></domain-ext:schedule>`)
}

func domDeleteExt(name, ext, clTRID string) string {
	return objCmdExt("domain", "delete", "<domain:name>"+name+"</domain:name>", ext, clTRID)
}

type euridDel struct {
	s    *Server
	a, b net.Conn
	ex   time.Time
}

func newEuridDel(t *testing.T, mut func(*Config)) euridDel {
	t.Helper()
	cfg := euridCfg(t)
	if mut != nil {
		mut(&cfg)
	}
	s := New(cfg)
	addr := startServer(t, s)
	e := euridDel{s: s, a: connAs(t, addr, "reg-a"), b: connAs(t, addr, "reg-b")}
	ex, err := time.Parse("2006-01-02", exDateOf(t, roundTrip(t, e.a, domInfo("example.com", "", "", "I-0"))))
	require.NoError(t, err)
	e.ex = ex
	return e
}

func (e euridDel) date(d time.Duration) string { return e.s.clock.Now().Add(d).Format("2006-01-02") }

func TestEuridScheduleDeleteInfoWire(t *testing.T) {
	e := newEuridDel(t, nil)
	got := roundTrip(t, e.a, domDeleteExt("example.com", schedExt(e.date(10*24*time.Hour)), "D-1"))
	require.Contains(t, got, `code="1000"`)
	info := roundTrip(t, e.a, domInfo("example.com", "", "", "I-1"))
	assert.NotContains(t, info, "serverHold")
	assert.NotContains(t, info, "pendingDelete")
	assert.Contains(t, info, `<domain-ext:infData xmlns:domain-ext="`+euridDomExtNS+`"><domain-ext:deletionDate>`)
	assert.NotContains(t, info, "quarantined")

	// second schedule replaces the first
	require.Contains(t, roundTrip(t, e.a, domDeleteExt("example.com", schedExt(e.date(20*24*time.Hour)), "D-2")), `code="1000"`)
	info2 := roundTrip(t, e.a, domInfo("example.com", "", "", "I-2"))
	assert.NotEqual(t, info, info2)
	assert.Equal(t, 1, strings.Count(info2, "deletionDate>")/2)

	// cancel clears it
	require.Contains(t, roundTrip(t, e.a, domDeleteExt("example.com", delExt(euridDomExtNS, `<domain-ext:cancel/>`), "D-3")), `code="1000"`)
	assert.NotContains(t, roundTrip(t, e.a, domInfo("example.com", "", "", "I-3")), "domain-ext")
}

func TestEuridScheduleInfoNamespaceForms(t *testing.T) {
	cfg := func(_ *Config) {}
	e := newEuridDel(t, cfg)
	require.Contains(t, roundTrip(t, e.a, domDeleteExt("example.com", schedExt(e.date(10*24*time.Hour)), "D-1")), `code="1000"`)

	addr := startServer(t, e.s)
	alias := dialServer(t, addr)
	require.Contains(t, roundTrip(t, alias, loginFull("reg-a", "pw", "", []string{domNS}, []string{euridDomExtAlias}, "L-1")), `code="1000"`)
	assert.Contains(t, roundTrip(t, alias, domInfo("example.com", "", "", "I-1")), `<domain-ext:infData xmlns:domain-ext="`+euridDomExtAlias+`">`)

	canon := dialServer(t, addr)
	require.Contains(t, roundTrip(t, canon, loginFull("reg-a", "pw", "", []string{domNS}, []string{euridDomExtNS}, "L-1")), `code="1000"`)
	assert.Contains(t, roundTrip(t, canon, domInfo("example.com", "", "", "I-1")), `<domain-ext:infData xmlns:domain-ext="`+euridDomExtNS+`">`)
}

func TestEuridScheduleInfoStrictUndeclared(t *testing.T) {
	e := newEuridDel(t, func(c *Config) { c.StrictServices = true })
	addr := startServer(t, e.s)
	decl := dialServer(t, addr)
	require.Contains(t, roundTrip(t, decl, loginFull("reg-a", "pw", "", []string{domNS}, []string{euridDomExtNS}, "L-0")), `code="1000"`)
	require.Contains(t, roundTrip(t, decl, domDeleteExt("example.com", schedExt(e.date(10*24*time.Hour)), "D-1")), `code="1000"`)
	assert.Contains(t, roundTrip(t, decl, domInfo("example.com", "", "", "I-0")), "domain-ext:deletionDate")
	c := dialServer(t, addr)
	require.Contains(t, roundTrip(t, c, loginFull("reg-a", "pw", "", []string{domNS}, nil, "L-1")), `code="1000"`)
	assert.NotContains(t, roundTrip(t, c, domInfo("example.com", "", "", "I-1")), "domain-ext")
}

func TestEuridDeleteRefusalsWire(t *testing.T) {
	e := newEuridDel(t, nil)
	send := func(c net.Conn, ext string) string {
		return roundTrip(t, c, domDeleteExt("example.com", ext, "D"))
	}
	assert.Contains(t, send(e.a, delExt(euridDomExtNS, `<domain-ext:schedule/>`)), `code="2003"`)
	assert.Contains(t, send(e.a, delExt(euridDomExtNS, ``)), `code="2003"`)
	assert.Contains(t, send(e.a, schedExt("garbage")), `code="2005"`)
	assert.Contains(t, send(e.a, schedExt(e.date(0))), `code="2004"`)
	assert.Contains(t, send(e.a, schedExt(e.date(-24*time.Hour))), `code="2004"`)
	assert.Contains(t, send(e.a, schedExt(e.ex.Add(48*time.Hour).Format("2006-01-02"))), `code="2004"`)
	both := delExt(euridDomExtNS, `<domain-ext:schedule><domain-ext:delDate>`+e.date(24*time.Hour)+`</domain-ext:delDate></domain-ext:schedule><domain-ext:cancel/>`)
	assert.Contains(t, send(e.a, both), `code="2001"`)
	cancel := delExt(euridDomExtNS, `<domain-ext:cancel/>`)
	assert.Contains(t, send(e.a, cancel), `code="2304"`)
	assert.Contains(t, send(e.b, cancel), `code="2201"`)
	assert.Contains(t, send(e.b, schedExt(e.date(24*time.Hour))), `code="2201"`)
}

func quarCfg(c *Config) { c.Quarantine = 40 * 24 * time.Hour }

func TestEuridQuarantineWire(t *testing.T) {
	e := newEuridDel(t, quarCfg)
	require.Contains(t, roundTrip(t, e.a, domDelete("example.com", "D-1")), `code="1000"`)
	info := roundTrip(t, e.a, domInfo("example.com", "", "", "I-1"))
	for _, want := range []string{`s="serverHold"`, `s="pendingDelete"`, `<domain-ext:quarantined>true</domain-ext:quarantined>`, `<domain-ext:availableDate>`, `<domain-ext:deletionDate>`} {
		assert.Contains(t, info, want)
	}
	assert.Less(t, strings.Index(info, "quarantined>"), strings.Index(info, "availableDate>"))
	assert.Less(t, strings.Index(info, "availableDate>"), strings.Index(info, "deletionDate>"))

	assert.Contains(t, roundTrip(t, e.b, domInfo("example.com", "", "", "I-2")), `code="2303"`)
	assert.Contains(t, roundTrip(t, e.a, domCheck("example.com", "K-1")), `avail="0"`)
	assert.Contains(t, roundTrip(t, e.a, domUpdate("example.com", `<domain:chg><domain:authInfo><domain:pw>n</domain:pw></domain:authInfo></domain:chg>`, "U-1")), `code="2304"`)
	assert.Contains(t, roundTrip(t, e.a, domDelete("example.com", "D-2")), `code="2304"`)
	assert.Contains(t, roundTrip(t, e.a, domDeleteExt("example.com", delExt(euridDomExtNS, `<domain-ext:cancel/>`), "D-3")), `code="2304"`)
	assert.Contains(t, roundTrip(t, e.b, domTransfer("example.com", "request", "pw-ex", "", "", "T-1")), `code="2304"`)
	require.NoError(t, e.s.global.CheckInvariants())
}

func TestEuridScheduledDeleteFiresOnClockWire(t *testing.T) {
	e := newEuridDel(t, quarCfg)
	require.Contains(t, roundTrip(t, e.a, domDeleteExt("example.com", schedExt(e.date(10*24*time.Hour)), "D-1")), `code="1000"`)
	_, err := e.s.AdvanceBy("+11d")
	require.NoError(t, err)
	info := roundTrip(t, e.a, domInfo("example.com", "", "", "I-1"))
	assert.Contains(t, info, `<domain-ext:quarantined>true</domain-ext:quarantined>`)
	_, err = e.s.AdvanceBy("+41d")
	require.NoError(t, err)
	assert.Contains(t, roundTrip(t, e.a, domInfo("example.com", "", "", "I-2")), `code="2303"`)
}

func TestEuridScheduledDeleteQuarantineOffPurges(t *testing.T) {
	e := newEuridDel(t, nil)
	require.Contains(t, roundTrip(t, e.a, domDeleteExt("example.com", schedExt(e.date(10*24*time.Hour)), "D-1")), `code="1000"`)
	_, err := e.s.AdvanceBy("+11d")
	require.NoError(t, err)
	assert.Contains(t, roundTrip(t, e.a, domInfo("example.com", "", "", "I-1")), `code="2303"`)
}

func TestEuridRenewRestoreAndPurgeWire(t *testing.T) {
	e := newEuridDel(t, quarCfg)
	exStr := exDateOf(t, roundTrip(t, e.a, domInfo("example.com", "", "", "I-0")))[:10]
	require.Contains(t, roundTrip(t, e.a, domDelete("example.com", "D-1")), `code="1000"`)

	assert.Contains(t, roundTrip(t, e.b, domRenew("example.com", exStr, "1", "y", "R-0")), `code="2201"`)
	got := roundTrip(t, e.a, domRenew("example.com", exStr, "1", "y", "R-1"))
	require.Contains(t, got, `code="1000"`)
	assert.Contains(t, got, `<domain:renData`)
	info := roundTrip(t, e.a, domInfo("example.com", "", "", "I-1"))
	assert.NotContains(t, info, "pendingDelete")
	assert.NotContains(t, info, "quarantined")
	assert.NotContains(t, info, "serverHold")

	// other.com: delete, wait out quarantine, poll message, registrable again
	require.Contains(t, roundTrip(t, e.a, domDelete("other.com", "D-2")), `code="1000"`)
	_, err := e.s.AdvanceBy("+41d")
	require.NoError(t, err)
	assert.Contains(t, roundTrip(t, e.a, domRenew("other.com", exStr, "1", "y", "R-2")), `code="2303"`)
	assert.Contains(t, roundTrip(t, e.a, domCheck("other.com", "K-1")), `avail="1"`)
	poll := roundTrip(t, e.a, pollFrame("req", "", "P-1"))
	require.Contains(t, poll, `code="1301"`)
	assert.Contains(t, poll, "other.com was deleted at the end of its quarantine period.")
	id := msgIDRe.FindStringSubmatch(poll)
	require.NotNil(t, id, poll)
	require.Contains(t, roundTrip(t, e.a, pollFrame("ack", id[1], "P-2")), `code="1000"`)
	assert.Contains(t, roundTrip(t, e.a, pollFrame("req", "", "P-3")), `code="1300"`)
	assert.Contains(t, roundTrip(t, e.b, pollFrame("req", "", "P-4")), `code="1300"`)
}

func TestEuridNoExtDeleteUnchanged(t *testing.T) {
	e := newEuridDel(t, nil)
	require.Contains(t, roundTrip(t, e.a, domDelete("example.com", "D-1")), `code="1000"`)
	assert.Contains(t, roundTrip(t, e.a, domInfo("example.com", "", "", "I-1")), `code="2303"`)
}
