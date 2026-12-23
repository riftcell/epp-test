//go:build unit

package eppsim

import (
	"net"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const secDNS10NS = "urn:ietf:params:xml:ns:secDNS-1.0"

func TestSecDNSStatefulGreetingAdvertisesExtension(t *testing.T) {
	addr := statefulAddr(t, fixedCfg(t))
	g := dialServerRaw(t, addr)
	assert.Contains(t, g, `<svcExtension><extURI>`+secDNSNS+`</extURI></svcExtension></svcMenu>`)

	c := connAs(t, addr, "reg-a")
	got := roundTrip(t, c, helloFrame())
	assert.Contains(t, got, `<svcExtension><extURI>`+secDNSNS+`</extURI></svcExtension></svcMenu>`)
}

func TestSecDNSStatelessGreetingUnchanged(t *testing.T) {
	g := dialServerRaw(t, startServer(t, New(Config{Mode: ModeStateless})))
	assert.NotContains(t, g, "svcExtension")
}

func TestSecDNS10Rejected(t *testing.T) {
	for _, strict := range []bool{false, true} {
		cfg := fixedCfg(t)
		cfg.StrictServices = strict
		c := connAs(t, statefulAddr(t, cfg), "reg-a")
		frm := xmlDecl + `<epp xmlns="` + eppNS + `"><command><check><domain:check xmlns:domain="` + domNS + `"><domain:name>a.example</domain:name></domain:check></check>` +
			`<extension><secDNS:create xmlns:secDNS="` + secDNS10NS + `"><secDNS:keyTag>1</secDNS:keyTag></secDNS:create></extension><clTRID>X-10</clTRID></command></epp>`
		got := roundTrip(t, c, frm)
		require.Contains(t, got, `code="2103"`, "strict=%v", strict)
		assert.Contains(t, got, `<epp:undef>`+secDNS10NS+`</epp:undef>`)
		assert.Contains(t, got, `secDNS-1.0 (RFC 4310) is not supported; use `+secDNSNS)
	}
}

const (
	sha1Hex   = "49FD46E6C4B45C55D4AC49FD46E6C4B45C55D4AC"
	sha256Hex = "38EC35D5B3A34B33C99B1C3E0D1B2D8FA4F0B7C1E7F5E5C1E2D2A5F6B1C3D4E5"
)

func secDNSXML(local, attrs, inner string) string {
	return `<secDNS:` + local + ` xmlns:secDNS="` + secDNSNS + `"` + attrs + `>` + inner + `</secDNS:` + local + `>`
}

func dsXML(tag, alg, dt, digest string) string {
	return `<secDNS:dsData><secDNS:keyTag>` + tag + `</secDNS:keyTag><secDNS:alg>` + alg + `</secDNS:alg><secDNS:digestType>` + dt +
		`</secDNS:digestType><secDNS:digest>` + digest + `</secDNS:digest></secDNS:dsData>`
}

// objCmdExt builds an object command carrying an <extension> payload.
func objCmdExt(obj, op, body, ext, clTRID string) string {
	ns := map[string]string{"domain": domNS, "contact": conNS, "host": hostNS}[obj]
	return eppCmd(`<`+op+`><`+obj+`:`+op+` xmlns:`+obj+`="`+ns+`">`+body+`</`+obj+`:`+op+`></`+op+`><extension>`+ext+`</extension>`, clTRID)
}

func secUpd(inner, attrs string) string {
	return objCmdExt("domain", "update", "<domain:name>example.com</domain:name>", secDNSXML("update", attrs, inner), "SU")
}

func secDNSCfg(t *testing.T) Config {
	cfg := fixedCfg(t)
	cfg.Limits.MaxDSRecords = 3
	return cfg
}

func TestSecDNSCreateAndInfoWire(t *testing.T) {
	s, _, c := domainEnv(t, secDNSCfg(t))
	body := `<domain:name>sec.com</domain:name><domain:registrant>regc1</domain:registrant><domain:authInfo><domain:pw>p</domain:pw></domain:authInfo>`
	ext := secDNSXML("create", "", `<secDNS:maxSigLife>604800</secDNS:maxSigLife>`+dsXML("12345", "3", "1", sha1Hex)+dsXML("54321", "8", "2", sha256Hex))
	require.Contains(t, roundTrip(t, c, objCmdExt("domain", "create", body, ext, "C-1")), `code="1000"`)
	got := roundTrip(t, c, domInfo("sec.com", "", "", "I-1"))
	assert.Contains(t, got, `</resData><extension><secDNS:infData xmlns:secDNS="`+secDNSNS+`"><secDNS:maxSigLife>604800</secDNS:maxSigLife><secDNS:dsData><secDNS:keyTag>12345</secDNS:keyTag><secDNS:alg>3</secDNS:alg><secDNS:digestType>1</secDNS:digestType><secDNS:digest>`+sha1Hex+`</secDNS:digest></secDNS:dsData><secDNS:dsData><secDNS:keyTag>54321</secDNS:keyTag>`)
	assert.NotContains(t, roundTrip(t, c, domInfo("example.com", "", "", "I-2")), "<extension>")
	assert.NoError(t, s.global.CheckInvariants())
}

func TestSecDNSCreateErrorsWire(t *testing.T) {
	_, _, c := domainEnv(t, secDNSCfg(t))
	create := func(ext string) string {
		body := `<domain:name>e.com</domain:name><domain:registrant>regc1</domain:registrant><domain:authInfo><domain:pw>p</domain:pw></domain:authInfo>`
		return roundTrip(t, c, objCmdExt("domain", "create", body, ext, "C-e"))
	}
	got := create(secDNSXML("create", "", `<secDNS:maxSigLife>100</secDNS:maxSigLife>`))
	assert.Contains(t, got, `code="2003"`)
	assert.Contains(t, got, `<epp:undef>secDNS:dsData</epp:undef>`)
	got = create(secDNSXML("create", "", `<secDNS:dsData><secDNS:keyTag>1</secDNS:keyTag><secDNS:alg>3</secDNS:alg><secDNS:digestType>1</secDNS:digestType><secDNS:digest>`+sha1Hex+`</secDNS:digest><secDNS:keyData><secDNS:flags>257</secDNS:flags><secDNS:protocol>3</secDNS:protocol><secDNS:alg>3</secDNS:alg><secDNS:pubKey>AQ==</secDNS:pubKey></secDNS:keyData></secDNS:dsData>`))
	assert.Contains(t, got, `code="2102"`)
	assert.Contains(t, create(secDNSXML("create", "", dsXML("70000", "3", "1", sha1Hex))), `<epp:undef>secDNS:keyTag</epp:undef>`)
}

func TestSecDNSUpdateWire(t *testing.T) {
	s, addr, c := domainEnv(t, secDNSCfg(t))
	ds1, ds2, ds3, ds4 := dsXML("1", "3", "1", sha1Hex), dsXML("2", "3", "1", sha1Hex), dsXML("3", "8", "2", sha256Hex), dsXML("4", "3", "1", sha1Hex)
	add := func(x ...string) string { return secUpd(`<secDNS:add>`+strings.Join(x, "")+`</secDNS:add>`, "") }

	// DS-only update, no domain:add/rem/chg.
	require.Contains(t, roundTrip(t, c, add(ds1, ds2)), `code="1000"`)
	require.Contains(t, roundTrip(t, c, add(ds3)), `code="1000"`)
	assert.Equal(t, 3, strings.Count(roundTrip(t, c, domInfo("example.com", "", "", "I-1")), "<secDNS:dsData>"))

	got := roundTrip(t, c, add(ds4))
	assert.Contains(t, got, `code="2306"`)
	assert.Contains(t, got, `<epp:undef>secDNS:dsData</epp:undef>`)
	assert.Contains(t, roundTrip(t, c, add(ds1)), `code="2302"`)

	got = roundTrip(t, c, secUpd(`<secDNS:rem>`+ds4+`</secDNS:rem>`, ""))
	assert.Contains(t, got, `code="2303"`)

	assert.Contains(t, roundTrip(t, c, secUpd(`<secDNS:chg><secDNS:maxSigLife>86400</secDNS:maxSigLife></secDNS:chg>`, "")), `code="1000"`)
	assert.Contains(t, roundTrip(t, c, domInfo("example.com", "", "", "I-2")), `<secDNS:maxSigLife>86400</secDNS:maxSigLife>`)

	// rem all + add in one command.
	got = roundTrip(t, c, secUpd(`<secDNS:rem><secDNS:all>true</secDNS:all></secDNS:rem><secDNS:add>`+ds4+`</secDNS:add>`, ""))
	require.Contains(t, got, `code="1000"`)
	info := roundTrip(t, c, domInfo("example.com", "", "", "I-3"))
	assert.Equal(t, 1, strings.Count(info, "<secDNS:dsData>"))
	assert.Contains(t, info, `<secDNS:keyTag>4</secDNS:keyTag>`)

	// all=false is a no-op; invalid boolean is a syntax error; all + dsData is a syntax error.
	assert.Contains(t, roundTrip(t, c, secUpd(`<secDNS:rem><secDNS:all>false</secDNS:all></secDNS:rem><secDNS:chg><secDNS:maxSigLife>86400</secDNS:maxSigLife></secDNS:chg>`, "")), `code="1000"`)
	assert.Equal(t, 1, strings.Count(roundTrip(t, c, domInfo("example.com", "", "", "I-4")), "<secDNS:dsData>"))
	assert.Contains(t, roundTrip(t, c, secUpd(`<secDNS:rem><secDNS:all>maybe</secDNS:all></secDNS:rem>`, "")), `code="2005"`)
	got = roundTrip(t, c, secUpd(`<secDNS:rem><secDNS:all>true</secDNS:all>`+ds4+`</secDNS:rem>`, ""))
	assert.Contains(t, got, `code="2005"`)
	assert.Contains(t, got, `<epp:undef>secDNS:rem</epp:undef>`)

	// urgent and keyData are unimplemented.
	assert.Contains(t, roundTrip(t, c, secUpd(`<secDNS:add>`+ds1+`</secDNS:add>`, ` urgent="true"`)), `code="2102"`)
	kd := `<secDNS:add><secDNS:keyData><secDNS:flags>257</secDNS:flags><secDNS:protocol>3</secDNS:protocol><secDNS:alg>3</secDNS:alg><secDNS:pubKey>AQ==</secDNS:pubKey></secDNS:keyData></secDNS:add>`
	assert.Contains(t, roundTrip(t, c, secUpd(kd, "")), `code="2102"`)
	assert.Contains(t, roundTrip(t, c, secUpd(`<secDNS:add></secDNS:add>`, "")), `code="2003"`)

	// value-level syntax errors.
	got = roundTrip(t, c, add(dsXML("70000", "3", "1", sha1Hex)))
	assert.Contains(t, got, `code="2005"`)
	assert.Contains(t, got, `<epp:undef>secDNS:keyTag</epp:undef>`)
	got = roundTrip(t, c, add(dsXML("9", "3", "1", "ZZ")))
	assert.Contains(t, got, `code="2005"`)
	assert.Contains(t, got, `<epp:undef>secDNS:digest</epp:undef>`)
	got = roundTrip(t, c, add(dsXML("9", "8", "2", sha1Hex)))
	assert.Contains(t, got, `code="2306"`)
	assert.Contains(t, got, `<epp:undef>secDNS:digest</epp:undef>`)

	// non-sponsor.
	b := connAs(t, addr, "reg-b")
	assert.Contains(t, roundTrip(t, b, add(ds1)), `code="2201"`)

	// prohibited.
	require.Contains(t, roundTrip(t, c, domUpdate("example.com", `<domain:add><domain:status s="clientUpdateProhibited"/></domain:add>`, "P-1")), `code="1000"`)
	assert.Contains(t, roundTrip(t, c, add(ds1)), `code="2304"`)

	assert.NoError(t, s.global.CheckInvariants())
}

func TestSecDNSStrictGatingWire(t *testing.T) {
	cfg := secDNSCfg(t)
	cfg.StrictServices = true
	s := New(cfg)
	addr := startServer(t, s)
	login := func(ext []string, id string) net.Conn {
		c := dialServer(t, addr)
		require.Contains(t, roundTrip(t, c, loginFull(id, "pw", "", []string{domNS, conNS, hostNS}, ext, "L")), `code="1000"`)
		return c
	}
	nosec := login(nil, "reg-a")
	body := `<domain:name>s.com</domain:name><domain:registrant>regc1</domain:registrant><domain:authInfo><domain:pw>p</domain:pw></domain:authInfo>`
	ext := secDNSXML("create", "", dsXML("1", "3", "1", sha1Hex))
	assert.Contains(t, roundTrip(t, nosec, objCmdExt("domain", "create", body, ext, "C")), `code="2103"`)

	with := login([]string{secDNSNS}, "reg-a")
	require.Contains(t, roundTrip(t, with, validContact("regc1", "K")), `code="1000"`) // registrant
	got := roundTrip(t, with, objCmdExt("domain", "create", body, ext, "C2"))
	require.Contains(t, got, `code="1000"`)
	assert.Contains(t, roundTrip(t, with, domInfo("s.com", "", "", "I")), `<secDNS:infData`)
	assert.NotContains(t, roundTrip(t, nosec, domInfo("s.com", "", "", "I")), `secDNS:infData`)
	assert.NoError(t, s.global.CheckInvariants())
}
