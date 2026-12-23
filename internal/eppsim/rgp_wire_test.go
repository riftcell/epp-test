//go:build unit

package eppsim

import (
	"bytes"
	"log"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const rgpNS = "urn:ietf:params:xml:ns:rgp-1.0"

const day = 24 * time.Hour

func rgpEnv(t *testing.T, mut func(*Config)) (*Server, net.Conn) {
	t.Helper()
	cfg := fixedCfg(t)
	cfg.RGP = true
	if mut != nil {
		mut(&cfg)
	}
	s, _, c := domainEnv(t, cfg)
	return s, c
}

func rgpInfoXML(status string) string {
	return `<extension><rgp:infData xmlns:rgp="` + rgpNS + `"><rgp:rgpStatus s="` + status + `"/></rgp:infData></extension>`
}

func fullReport() string {
	return `<rgp:report><rgp:preData>pre</rgp:preData><rgp:postData>post</rgp:postData>` +
		`<rgp:delTime>2026-01-15T10:00:00Z</rgp:delTime><rgp:resTime>2026-01-16T10:00:00Z</rgp:resTime>` +
		`<rgp:resReason>oops</rgp:resReason><rgp:statement>s1</rgp:statement><rgp:statement>s2</rgp:statement>` +
		`<rgp:other>x</rgp:other></rgp:report>`
}

func restoreFrame(name, op, report, extra, clTRID string) string {
	opAttr := ""
	if op != "" {
		opAttr = ` op="` + op + `"`
	}
	return eppCmd(`<update><domain:update xmlns:domain="`+domNS+`"><domain:name>`+name+`</domain:name>`+extra+`</domain:update></update>`+
		`<extension><rgp:update xmlns:rgp="`+rgpNS+`"><rgp:restore`+opAttr+`>`+report+`</rgp:restore></rgp:update></extension>`, clTRID)
}

func reqRestore(name, clTRID string) string {
	return restoreFrame(name, "request", "", "<domain:chg/>", clTRID)
}

func repRestore(name, report, clTRID string) string {
	return restoreFrame(name, "report", report, "<domain:chg/>", clTRID)
}

func deleteIt(t *testing.T, c net.Conn) {
	t.Helper()
	require.Contains(t, roundTrip(t, c, domDelete("example.com", "D")), `code="1001"`)
}

func TestRGPGreetingOffering(t *testing.T) {
	cfg := fixedCfg(t)
	assert.NotContains(t, dialServerRaw(t, statefulAddr(t, cfg)), rgpNS)
	cfg.RGP = true
	assert.Contains(t, dialServerRaw(t, statefulAddr(t, cfg)), `<extURI>`+secDNSNS+`</extURI><extURI>`+rgpNS+`</extURI>`)

	cfg.StrictServices = true
	c := dialServer(t, statefulAddr(t, cfg))
	assert.Contains(t, roundTrip(t, c, loginFull("u", "p", "", []string{domNS}, []string{rgpNS}, "L1")), `code="1000"`)
	cfg.RGP = false
	c = dialServer(t, statefulAddr(t, cfg))
	assert.Contains(t, roundTrip(t, c, loginFull("u", "p", "", []string{domNS}, []string{rgpNS}, "L2")), `code="2307"`)
}

func TestRGPDeleteInfoPurge(t *testing.T) {
	s, c := rgpEnv(t, nil)
	deleteIt(t, c)
	got := roundTrip(t, c, domInfo("example.com", "", "", "I1"))
	assert.Contains(t, got, `<domain:status s="pendingDelete"/>`)
	assert.NotContains(t, got, `s="ok"`)
	assert.Contains(t, got, rgpInfoXML("redemptionPeriod"))

	got = roundTrip(t, c, domCheck("example.com", "K1"))
	assert.Contains(t, got, `avail="0"`)
	assert.Contains(t, got, `Pending delete`)
	for i, f := range []string{
		domUpdate("example.com", `<domain:chg><domain:authInfo><domain:pw>n</domain:pw></domain:authInfo></domain:chg>`, "P1"),
		domRenew("example.com", "2027-01-15", "1", "y", "P2"),
		domDelete("example.com", "P3"),
	} {
		got = roundTrip(t, c, f)
		assert.Contains(t, got, `code="2304"`, i)
		assert.Contains(t, got, `<epp:undef>pendingDelete</epp:undef>`, i)
	}

	s.Clock().Advance(30 * day)
	assert.Contains(t, roundTrip(t, c, domInfo("example.com", "", "", "I2")), rgpInfoXML("pendingDelete"))
	s.Clock().Advance(5 * day)
	assert.Contains(t, roundTrip(t, c, domInfo("example.com", "", "", "I3")), `code="2303"`)
	assert.Contains(t, roundTrip(t, c, domCheck("example.com", "K2")), `avail="1"`)
	require.NoError(t, s.global.CheckInvariants())
}

func TestRGPInfoWithDSOrdersSecDNSFirst(t *testing.T) {
	_, c := rgpEnv(t, nil)
	ext := secDNSXML("update", "", `<secDNS:add>`+dsXML("12345", "3", "1", sha1Hex)+`</secDNS:add>`)
	require.Contains(t, roundTrip(t, c, objCmdExt("domain", "update", "<domain:name>example.com</domain:name>", ext, "SD")), `code="1000"`)
	deleteIt(t, c)
	got := roundTrip(t, c, domInfo("example.com", "", "", "I1"))
	a, b := strings.Index(got, "<secDNS:infData"), strings.Index(got, "<rgp:infData")
	assert.True(t, a >= 0 && b > a, got)
}

func TestRGPOverridesDeleteGraceWithWarning(t *testing.T) {
	var buf bytes.Buffer
	prev := log.Writer()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(prev) })
	_, c := rgpEnv(t, func(cfg *Config) { cfg.DeleteGrace = 24 * time.Hour })
	assert.Contains(t, buf.String(), "warning: --delete-grace is ignored because --rgp is on")
	deleteIt(t, c)
	assert.Contains(t, roundTrip(t, c, domInfo("example.com", "", "", "I1")), rgpInfoXML("redemptionPeriod"))
}

func TestRGPStrictGatesInfData(t *testing.T) {
	cfg := fixedCfg(t)
	cfg.RGP = true
	cfg.StrictServices = true
	addr := statefulAddr(t, cfg)
	objs := []string{domNS, conNS, hostNS}
	for i, ext := range [][]string{nil, {rgpNS}} {
		c := dialServer(t, addr)
		require.Contains(t, roundTrip(t, c, loginFull("reg-a", "pw", "", objs, ext, "L")), `code="1000"`)
		ensureRegistrant(t, c)
		name := []string{"plain.com", "rgp.com"}[i]
		require.Contains(t, roundTrip(t, c, domCreatePW(name, "pw", "C")), `code="1000"`)
		require.Contains(t, roundTrip(t, c, domDelete(name, "D")), `code="1001"`)
		got := roundTrip(t, c, domInfo(name, "", "", "I"))
		if ext == nil {
			assert.NotContains(t, got, "rgp:infData")
		} else {
			assert.Contains(t, got, rgpInfoXML("redemptionPeriod"))
		}
	}
}

func TestRGPRestoreRequestReport(t *testing.T) {
	s, c := rgpEnv(t, nil)
	assert.Contains(t, roundTrip(t, c, reqRestore("example.com", "R0")), `code="2304"`)
	deleteIt(t, c)

	got := roundTrip(t, c, reqRestore("example.com", "R1"))
	assert.Contains(t, got, `code="1000"`)
	assert.Contains(t, got, `<extension><rgp:upData xmlns:rgp="`+rgpNS+`"><rgp:rgpStatus s="pendingRestore"/></rgp:upData></extension>`)
	assert.Contains(t, roundTrip(t, c, domInfo("example.com", "", "", "I1")), rgpInfoXML("pendingRestore"))
	assert.Contains(t, roundTrip(t, c, reqRestore("example.com", "R2")), `code="2304"`)

	got = roundTrip(t, c, repRestore("example.com", strings.Replace(fullReport(), "2026-01-15T10:00:00Z", "2020-01-01T00:00:00Z", 1), "R3"))
	assert.Contains(t, got, `code="1000"`)
	assert.NotContains(t, got, "rgp:")
	got = roundTrip(t, c, domInfo("example.com", "", "", "I2"))
	assert.NotContains(t, got, "pendingDelete")
	assert.NotContains(t, got, "rgp:infData")
	assert.Contains(t, got, `<domain:status s="ok"/>`)
	assert.Contains(t, got, `<domain:exDate>2027-01-15T10:00:00Z</domain:exDate>`)

	s.Clock().Advance(60 * day)
	assert.Contains(t, roundTrip(t, c, domInfo("example.com", "", "", "I3")), `code="1000"`)
	require.NoError(t, s.global.CheckInvariants())
}

func TestRGPReportBeforeRequest(t *testing.T) {
	_, c := rgpEnv(t, nil)
	deleteIt(t, c)
	got := roundTrip(t, c, repRestore("example.com", fullReport(), "R1"))
	assert.Contains(t, got, `code="2304"`)
}

func TestRGPReportValidation(t *testing.T) {
	_, c := rgpEnv(t, nil)
	deleteIt(t, c)
	require.Contains(t, roundTrip(t, c, reqRestore("example.com", "R0")), `code="1000"`)
	rep := func(old, nw string) string { return strings.Replace(fullReport(), old, nw, 1) }
	st := `<rgp:statement>s1</rgp:statement>`
	cases := []struct{ report, code, value string }{
		{rep(`<rgp:preData>pre</rgp:preData>`, ""), "2003", "rgp:preData"},
		{rep(`<rgp:postData>post</rgp:postData>`, ""), "2003", "rgp:postData"},
		{rep(`<rgp:resReason>oops</rgp:resReason>`, ""), "2003", "rgp:resReason"},
		{rep(`<rgp:statement>s2</rgp:statement>`, ""), "2003", "rgp:statement"},
		{rep(st, st+st), "2005", "rgp:statement"},
		{rep("2026-01-15T10:00:00Z", "yesterday"), "2005", "rgp:delTime"},
		{rep("2026-01-16T10:00:00Z", "2026-01-16"), "2005", "rgp:resTime"},
	}
	for i, tc := range cases {
		got := roundTrip(t, c, repRestore("example.com", tc.report, "V"))
		assert.Contains(t, got, `code="`+tc.code+`"`, i)
		assert.Contains(t, got, `<epp:undef>`+tc.value+`</epp:undef>`, i)
	}
}

func TestRGPRestoreOpErrors(t *testing.T) {
	cfg := fixedCfg(t)
	_, _, c0 := domainEnv(t, cfg)
	got := roundTrip(t, c0, reqRestore("example.com", "O0"))
	assert.Contains(t, got, `code="2102"`)
	assert.Contains(t, got, `<epp:undef>rgp:restore</epp:undef>`)

	_, c := rgpEnv(t, nil)
	deleteIt(t, c)
	chk := func(f, code, value string) {
		t.Helper()
		got := roundTrip(t, c, f)
		assert.Contains(t, got, `code="`+code+`"`)
		assert.Contains(t, got, `<epp:undef>`+value+`</epp:undef>`)
	}
	chk(restoreFrame("example.com", "report", "", "<domain:chg/>", "O1"), "2003", "rgp:report")
	chk(restoreFrame("example.com", "request", fullReport(), "<domain:chg/>", "O2"), "2005", "rgp:restore")
	chk(restoreFrame("example.com", "", "", "<domain:chg/>", "O3"), "2003", "op")
	chk(restoreFrame("example.com", "bogus", "", "<domain:chg/>", "O4"), "2005", "bogus")
	chk(eppCmd(`<update><domain:update xmlns:domain="`+domNS+`"><domain:name>example.com</domain:name></domain:update></update>`+
		`<extension><rgp:update xmlns:rgp="`+rgpNS+`"/></extension>`, "O5"), "2003", "rgp:restore")
	chk(restoreFrame("example.com", "request", "", `<domain:add><domain:status s="clientHold"/></domain:add>`, "O6"), "2306", "rgp:restore")
	chk(restoreFrame("example.com", "request", "", `<domain:chg><domain:registrant>x</domain:registrant></domain:chg>`, "O7"), "2306", "rgp:restore")
	secExt := `<secDNS:update xmlns:secDNS="` + secDNSNS + `"><secDNS:rem><secDNS:all>true</secDNS:all></secDNS:rem></secDNS:update>`
	f := eppCmd(`<update><domain:update xmlns:domain="`+domNS+`"><domain:name>example.com</domain:name></domain:update></update>`+
		`<extension><rgp:update xmlns:rgp="`+rgpNS+`"><rgp:restore op="request"/></rgp:update>`+secExt+`</extension>`, "O8")
	chk(f, "2306", "rgp:restore")
}

func TestRGPRestoreNonSponsor(t *testing.T) {
	_, addr, c := domainEnv(t, func() Config { cfg := fixedCfg(t); cfg.RGP = true; return cfg }())
	deleteIt(t, c)
	b := connAs(t, addr, "reg-b")
	assert.Contains(t, roundTrip(t, b, reqRestore("example.com", "N1")), `code="2201"`)
}

func TestRGPLapsedRestoreKeepsRedemptionClock(t *testing.T) {
	s, c := rgpEnv(t, nil)
	deleteIt(t, c)
	require.Contains(t, roundTrip(t, c, reqRestore("example.com", "R1")), `code="1000"`)
	s.Clock().Advance(7 * day)
	assert.Contains(t, roundTrip(t, c, domInfo("example.com", "", "", "I1")), rgpInfoXML("redemptionPeriod"))
	s.Clock().Advance(28 * day) // 35d after delete
	assert.Contains(t, roundTrip(t, c, domInfo("example.com", "", "", "I2")), `code="2303"`)
	require.NoError(t, s.global.CheckInvariants())
}

func TestRGPRestoreRequestModeWire(t *testing.T) {
	_, c := rgpEnv(t, func(cfg *Config) { cfg.RestoreMode = "request" })
	deleteIt(t, c)
	got := roundTrip(t, c, reqRestore("example.com", "R1"))
	assert.Contains(t, got, `code="1000"`)
	assert.NotContains(t, got, "rgp:upData")
	info := roundTrip(t, c, domInfo("example.com", "", "", "I1"))
	assert.NotContains(t, info, "rgp:rgpStatus")
	assert.NotContains(t, info, `s="pendingDelete"`)
	assert.Contains(t, roundTrip(t, c, repRestore("example.com", fullReport(), "R2")), `code="2304"`)
}
