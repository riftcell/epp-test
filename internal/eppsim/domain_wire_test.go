//go:build unit

package eppsim

import (
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// domainEnv starts a server and creates example.com (ns1/ns2.ext.net, admin adm1, pw dom-pw-1) as reg-a.
func domainEnv(t *testing.T, cfg Config) (*Server, string, net.Conn) {
	t.Helper()
	s := New(cfg)
	addr := startServer(t, s)
	c := connAs(t, addr, "reg-a")
	ensureRegistrant(t, c)
	require.Contains(t, roundTrip(t, c, validContact("adm1", "S-1")), `code="1000"`)
	for i, h := range []string{"ns1.ext.net", "ns2.ext.net", "ns3.ext.net"} {
		require.Contains(t, roundTrip(t, c, hostCreate(h, "S-h"+string(rune('1'+i)))), `code="1000"`)
	}
	body := `<domain:name>example.com</domain:name><domain:ns><domain:hostObj>ns1.ext.net</domain:hostObj><domain:hostObj>ns2.ext.net</domain:hostObj></domain:ns>` +
		`<domain:registrant>regc1</domain:registrant><domain:contact type="admin">adm1</domain:contact>` +
		`<domain:authInfo><domain:pw>dom-pw-1</domain:pw></domain:authInfo>`
	require.Contains(t, roundTrip(t, c, objCmd("domain", "create", body, "S-c")), `code="1000"`)
	return s, addr, c
}

func TestDomainLifecycleWire(t *testing.T) {
	_, _, c := domainEnv(t, fixedCfg(t))

	want := `<domain:infData xmlns:domain="urn:ietf:params:xml:ns:domain-1.0"><domain:name>example.com</domain:name><domain:roid>1-MOCK</domain:roid><domain:status s="ok"/><domain:registrant>regc1</domain:registrant><domain:contact type="admin">adm1</domain:contact><domain:ns><domain:hostObj>ns1.ext.net</domain:hostObj><domain:hostObj>ns2.ext.net</domain:hostObj></domain:ns><domain:clID>reg-a</domain:clID><domain:crID>reg-a</domain:crID><domain:crDate>2026-01-15T10:00:00Z</domain:crDate><domain:exDate>2027-01-15T10:00:00Z</domain:exDate><domain:authInfo><domain:pw>dom-pw-1</domain:pw></domain:authInfo></domain:infData>`
	assert.Contains(t, roundTrip(t, c, domInfo("example.com", "", "", "I-1")), want)

	got := roundTrip(t, c, domInfo("nosuch.example", "", "", "I-2"))
	assert.Contains(t, got, `code="2303"`)
	assert.Contains(t, got, `<epp:undef>nosuch.example</epp:undef>`)

	assert.Contains(t, roundTrip(t, c, domUpdate("example.com", `<domain:add><domain:ns><domain:hostObj>ns3.ext.net</domain:hostObj></domain:ns></domain:add>`, "U-1")), `code="1000"`)
	got = roundTrip(t, c, domInfo("example.com", "", "", "I-3"))
	assert.Contains(t, got, `<domain:crDate>2026-01-15T10:00:00Z</domain:crDate><domain:upID>reg-a</domain:upID><domain:upDate>2026-01-15T10:00:00Z</domain:upDate><domain:exDate>`)

	rem := func(hs ...string) string {
		s := `<domain:rem><domain:ns>`
		for _, h := range hs {
			s += `<domain:hostObj>` + h + `</domain:hostObj>`
		}
		return s + `</domain:ns></domain:rem>`
	}
	assert.Contains(t, roundTrip(t, c, domUpdate("example.com", rem("ns1.ext.net", "ns2.ext.net", "ns3.ext.net"), "U-2")), `code="1000"`)
	got = roundTrip(t, c, domInfo("example.com", "", "", "I-4"))
	assert.Contains(t, got, `<domain:status s="inactive"/>`)
	assert.NotContains(t, got, `<domain:ns>`)

	got = roundTrip(t, c, domUpdate("example.com", `<domain:add><domain:ns><domain:hostObj>ns1.ext.net</domain:hostObj></domain:ns></domain:add>`, "U-3"))
	assert.Contains(t, got, `code="2306"`)
	assert.Contains(t, got, `<epp:undef>domain:ns</epp:undef>`)

	got = roundTrip(t, c, domUpdate("example.com", `<domain:add><domain:ns><domain:hostObj>nohost.ext.net</domain:hostObj></domain:ns></domain:add>`, "U-4"))
	assert.Contains(t, got, `code="2303"`)
	got = roundTrip(t, c, domUpdate("example.com", `<domain:add><domain:ns><domain:hostAttr><domain:hostName>ns1.ext.net</domain:hostName></domain:hostAttr></domain:ns></domain:add>`, "U-5"))
	assert.Contains(t, got, `code="2102"`)
	got = roundTrip(t, c, domUpdate("example.com", `<domain:chg><domain:registrant>ghost</domain:registrant></domain:chg>`, "U-6"))
	assert.Contains(t, got, `code="2303"`)
	for i, st := range []string{"serverHold", "ok"} {
		got = roundTrip(t, c, domUpdate("example.com", `<domain:add><domain:status s="`+st+`"/></domain:add>`, "U-7"+string(rune('a'+i))))
		assert.Contains(t, got, `code="2306"`, st)
	}
}

func TestDomainSponsorshipWire(t *testing.T) {
	_, addr, _ := domainEnv(t, fixedCfg(t))
	b := connAs(t, addr, "reg-b")

	got := roundTrip(t, b, domInfo("example.com", "", "", "B-1"))
	assert.Contains(t, got, `code="1000"`)
	assert.Contains(t, got, `<domain:exDate>2027-01-15T10:00:00Z</domain:exDate></domain:infData>`)
	assert.NotContains(t, got, `<domain:authInfo>`)

	assert.Contains(t, roundTrip(t, b, domInfo("example.com", "", "wrong", "B-2")), `code="2202"`)
	assert.Contains(t, roundTrip(t, b, domInfo("example.com", "", "dom-pw-1", "B-3")), `<domain:authInfo><domain:pw>dom-pw-1</domain:pw></domain:authInfo>`)

	assert.Contains(t, roundTrip(t, b, domUpdate("example.com", `<domain:chg><domain:authInfo><domain:pw>x</domain:pw></domain:authInfo></domain:chg>`, "B-4")), `code="2201"`)
	assert.Contains(t, roundTrip(t, b, domRenew("example.com", "2027-01-15", "1", "y", "B-5")), `code="2201"`)
	assert.Contains(t, roundTrip(t, b, domDelete("example.com", "B-6")), `code="2201"`)
}

func TestDomainStatusesWire(t *testing.T) {
	_, _, c := domainEnv(t, fixedCfg(t))
	add := func(st string) string { return `<domain:add><domain:status s="` + st + `"/></domain:add>` }
	remst := func(st string) string { return `<domain:rem><domain:status s="` + st + `"/></domain:rem>` }

	require.Contains(t, roundTrip(t, c, domUpdate("example.com", add("clientUpdateProhibited"), "P-1")), `code="1000"`)
	got := roundTrip(t, c, domUpdate("example.com", add("clientHold"), "P-2"))
	assert.Contains(t, got, `code="2304"`)
	assert.Contains(t, got, `<epp:undef>clientUpdateProhibited</epp:undef>`)
	assert.Contains(t, roundTrip(t, c, domUpdate("example.com", remst("clientUpdateProhibited")+add("clientHold"), "P-3")), `code="1000"`)

	require.Contains(t, roundTrip(t, c, domUpdate("example.com", add("clientDeleteProhibited"), "P-4")), `code="1000"`)
	assert.Contains(t, roundTrip(t, c, domDelete("example.com", "P-5")), `code="2304"`)
	require.Contains(t, roundTrip(t, c, domUpdate("example.com", add("clientRenewProhibited"), "P-6")), `code="1000"`)
	assert.Contains(t, roundTrip(t, c, domRenew("example.com", "2027-01-15", "1", "y", "P-7")), `code="2304"`)
}

func TestDomainServerStatusWire(t *testing.T) {
	s, _, c := domainEnv(t, fixedCfg(t))
	chg := `<domain:chg><domain:authInfo><domain:pw>n</domain:pw></domain:authInfo></domain:chg>`

	require.NoError(t, s.global.SetServerStatus("example.com", "serverUpdateProhibited"))
	got := roundTrip(t, c, domUpdate("example.com", chg, "V-1"))
	assert.Contains(t, got, `code="2304"`)
	assert.Contains(t, got, `<epp:undef>serverUpdateProhibited</epp:undef>`)
	assert.Contains(t, roundTrip(t, c, domInfo("example.com", "", "", "V-2")), `<domain:status s="serverUpdateProhibited"/>`)

	require.NoError(t, s.global.SetServerStatus("example.com", "serverDeleteProhibited"))
	assert.Contains(t, roundTrip(t, c, domDelete("example.com", "V-3")), `code="2304"`)
	require.NoError(t, s.global.SetServerStatus("example.com", "serverRenewProhibited"))
	assert.Contains(t, roundTrip(t, c, domRenew("example.com", "2027-01-15", "1", "y", "V-4")), `code="2304"`)
}

func TestDomainRenewWire(t *testing.T) {
	_, _, c := domainEnv(t, fixedCfg(t))

	got := roundTrip(t, c, domRenew("example.com", "2027-01-15", "1", "y", "R-1"))
	assert.Contains(t, got, `code="1000"`)
	assert.Contains(t, got, `<domain:renData xmlns:domain="urn:ietf:params:xml:ns:domain-1.0"><domain:name>example.com</domain:name><domain:exDate>2028-01-15T10:00:00Z</domain:exDate></domain:renData>`)

	assert.Contains(t, roundTrip(t, c, domRenew("example.com", "2027-01-15", "1", "y", "R-2")), `code="2306"`)
	assert.Contains(t, roundTrip(t, c, domRenew("example.com", "", "1", "y", "R-3")), `code="2003"`)

	got = roundTrip(t, c, domRenew("example.com", "2028-01-15", "9", "y", "R-4"))
	assert.Contains(t, got, `code="2306"`)
	assert.Contains(t, got, `<epp:undef>domain:period</epp:undef>`)

	got = roundTrip(t, c, domRenew("example.com", "2028-01-15", "8", "y", "R-5"))
	assert.Contains(t, got, `code="1000"`)
	assert.Contains(t, got, `<domain:exDate>2036-01-15T10:00:00Z</domain:exDate>`)
}

func TestDomainMonthEndWire(t *testing.T) {
	cfg := fixedCfg(t)
	cfg.ClockStart = time.Date(2026, 1, 31, 10, 0, 0, 0, time.UTC)
	c := connAs(t, statefulAddr(t, cfg), "reg-a")
	ensureRegistrant(t, c)
	got := roundTrip(t, c, objCmd("domain", "create", `<domain:name>month.example</domain:name><domain:period unit="m">13</domain:period><domain:registrant>regc1</domain:registrant>`, "M-1"))
	assert.Contains(t, got, `code="1000"`)
	assert.Contains(t, got, `<domain:exDate>2027-02-28T10:00:00Z</domain:exDate>`)
}

func TestDomainHostsAttrWire(t *testing.T) {
	_, _, c := domainEnv(t, fixedCfg(t))
	require.Contains(t, roundTrip(t, c, hostCreate("ns1.example.com", "H-0", "192.0.2.1")), `code="1000"`)
	require.Contains(t, roundTrip(t, c, domUpdate("example.com", `<domain:add><domain:ns><domain:hostObj>ns1.example.com</domain:hostObj></domain:ns></domain:add>`, "H-0b")), `code="1000"`)

	got := roundTrip(t, c, domInfo("example.com", "all", "", "H-1"))
	assert.Contains(t, got, `<domain:host>ns1.example.com</domain:host>`)
	got = roundTrip(t, c, domInfo("example.com", "del", "", "H-2"))
	assert.NotContains(t, got, `<domain:host>`)
	assert.Contains(t, got, `<domain:ns>`)
	got = roundTrip(t, c, domInfo("example.com", "sub", "", "H-3"))
	assert.NotContains(t, got, `<domain:ns>`)
	assert.Contains(t, got, `<domain:host>ns1.example.com</domain:host>`)
	got = roundTrip(t, c, domInfo("example.com", "none", "", "H-4"))
	assert.NotContains(t, got, `<domain:ns>`)
	assert.NotContains(t, got, `<domain:host>`)
	assert.Contains(t, roundTrip(t, c, domInfo("example.com", "bogus", "", "H-5")), `code="2005"`)

	got = roundTrip(t, c, domDelete("example.com", "H-6"))
	assert.Contains(t, got, `code="2305"`)
	assert.Contains(t, got, `<epp:undef>ns1.example.com</epp:undef>`)
}

func TestDomainHostRenameWire(t *testing.T) {
	_, _, c := domainEnv(t, fixedCfg(t))
	got := roundTrip(t, c, hostUpdate("ns2.ext.net", `<host:chg><host:name>ns9.ext.net</host:name></host:chg>`, "N-1"))
	require.Contains(t, got, `code="1000"`)
	got = roundTrip(t, c, domInfo("example.com", "", "", "N-2"))
	assert.Contains(t, got, `<domain:hostObj>ns9.ext.net</domain:hostObj>`)
	assert.NotContains(t, got, `ns2.ext.net`)
}

func TestDomainDeleteImmediateWire(t *testing.T) {
	_, _, c := domainEnv(t, fixedCfg(t))
	assert.Contains(t, roundTrip(t, c, contactInfo("regc1", "", "X-0")), `<contact:status s="linked"/>`)

	assert.Contains(t, roundTrip(t, c, domDelete("example.com", "X-1")), `code="1000"`)
	assert.Contains(t, roundTrip(t, c, domInfo("example.com", "", "", "X-2")), `code="2303"`)
	assert.Contains(t, roundTrip(t, c, domCheck("example.com", "X-3")), `avail="1"`)
	got := roundTrip(t, c, contactInfo("regc1", "", "X-4"))
	assert.Contains(t, got, `<contact:status s="ok"/>`)
	assert.NotContains(t, got, `linked`)
	assert.Contains(t, roundTrip(t, c, objCmd("contact", "delete", `<contact:id>adm1</contact:id>`, "X-5")), `code="1000"`)
	assert.Contains(t, roundTrip(t, c, objCmd("host", "delete", `<host:name>ns1.ext.net</host:name>`, "X-6")), `code="1000"`)
}

func TestDomainDeleteGraceWire(t *testing.T) {
	cfg := fixedCfg(t)
	cfg.DeleteGrace = 24 * time.Hour
	s, _, c := domainEnv(t, cfg)

	got := roundTrip(t, c, domDelete("example.com", "G-1"))
	assert.Contains(t, got, `code="1001"`)
	assert.Contains(t, got, `<msg>Command completed successfully; action pending</msg>`)

	got = roundTrip(t, c, domInfo("example.com", "", "", "G-2"))
	assert.Contains(t, got, `<domain:status s="pendingDelete"/>`)
	assert.NotContains(t, got, `s="ok"`)

	got = roundTrip(t, c, domCheck("example.com", "G-3"))
	assert.Contains(t, got, `avail="0"`)
	assert.Contains(t, got, `<domain:reason>Pending delete</domain:reason>`)

	for i, f := range []string{
		domUpdate("example.com", `<domain:chg><domain:authInfo><domain:pw>n</domain:pw></domain:authInfo></domain:chg>`, "G-4"),
		domRenew("example.com", "2027-01-15", "1", "y", "G-5"),
		domDelete("example.com", "G-6"),
	} {
		got = roundTrip(t, c, f)
		assert.Contains(t, got, `code="2304"`, i)
		assert.Contains(t, got, `<epp:undef>pendingDelete</epp:undef>`, i)
	}
	assert.Contains(t, roundTrip(t, c, objCmd("contact", "delete", `<contact:id>regc1</contact:id>`, "G-7")), `code="2305"`)

	s.Clock().Advance(24 * time.Hour)
	assert.Contains(t, roundTrip(t, c, domInfo("example.com", "", "", "G-8")), `code="2303"`)
	assert.Contains(t, roundTrip(t, c, domCheck("example.com", "G-9")), `avail="1"`)
	assert.NotContains(t, roundTrip(t, c, contactInfo("regc1", "", "G-10")), `linked`)
}
