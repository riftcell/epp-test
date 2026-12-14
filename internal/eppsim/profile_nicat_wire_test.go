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

const nicatURN = "urn:ietf:params:xml:ns:at-ext-verification-1.0"

func nicatCfg(t *testing.T) Config {
	cfg := fixedCfg(t)
	cfg.RegistryProfile = "nicat"
	return cfg
}

func nicatDate(t *testing.T, d time.Duration) string {
	t.Helper()
	ts, err := time.Parse(time.RFC3339, wiringStart)
	require.NoError(t, err)
	return ts.Add(d).Format(time.RFC3339)
}

// nicatReport builds a verification element (local = create|update) in namespace ns around one report.
func nicatReportNS(ns, local, result, date, attrs, children string) string {
	r := `<verification:report` + attrs + `><verification:result>` + result + `</verification:result>`
	if date != "" {
		r += `<verification:verificationDate>` + date + `</verification:verificationDate>`
	}
	return `<verification:` + local + ` xmlns:verification="` + ns + `">` + r + children + `</verification:report></verification:` + local + `>`
}

func nicatReport(local, result, date, attrs string, children ...string) string {
	return nicatReportNS(nicatExt, local, result, date, attrs, strings.Join(children, ""))
}

func nicatCreate(id, ext, clTRID string) string {
	return objCmdExt("contact", "create", validContactBody(id), ext, clTRID)
}

func nicatUpdate(id, inner, ext, clTRID string) string {
	return objCmdExt("contact", "update", `<contact:id>`+id+`</contact:id>`+inner, ext, clTRID)
}

func nicatConn(t *testing.T, cfg Config) net.Conn {
	t.Helper()
	return connAs(t, statefulAddr(t, cfg), "reg-a")
}

func TestNicatCreateInfoVerified(t *testing.T) {
	c := nicatConn(t, nicatCfg(t))
	got := roundTrip(t, c, nicatCreate("v-1", nicatReport("create", "success", nicatDate(t, -time.Hour), "", `<verification:method>ID</verification:method>`), "C-1"))
	assert.Contains(t, got, `code="1000"`)
	got = roundTrip(t, c, contactInfo("v-1", "", "I-1"))
	assert.Contains(t, got, `code="1000"`)
	assert.Contains(t, got, `<verification:status s="verified"/>`)
	assert.Contains(t, got, `clID="reg-a"`)
	assert.Contains(t, got, `receivedDate="`+wiringStart+`"`)
	assert.Contains(t, got, `<verification:method>ID</verification:method>`)
}

func TestNicatFailureAndNone(t *testing.T) {
	c := nicatConn(t, nicatCfg(t))
	assert.Contains(t, roundTrip(t, c, nicatCreate("v-f", nicatReport("create", "failure", nicatDate(t, -time.Hour), ""), "C-1")), `code="1000"`)
	assert.Contains(t, roundTrip(t, c, contactInfo("v-f", "", "I-1")), `<verification:status s="failed"/>`)
	assert.Contains(t, roundTrip(t, c, validContact("v-n", "C-2")), `code="1000"`)
	assert.Contains(t, roundTrip(t, c, contactInfo("v-n", "", "I-2")), `<verification:status s="none"/>`)
}

func TestNicatReportOnlyUpdate(t *testing.T) {
	c := nicatConn(t, nicatCfg(t))
	require.Contains(t, roundTrip(t, c, validContact("v-u", "C-1")), `code="1000"`)
	rep := nicatReport("update", "success", nicatDate(t, -time.Hour), "")
	assert.Contains(t, roundTrip(t, c, nicatUpdate("v-u", `<contact:chg/>`, rep, "U-1")), `code="1000"`)
	assert.Contains(t, roundTrip(t, c, contactInfo("v-u", "", "I-1")), `<verification:status s="verified"/>`)

	rep = nicatReport("update", "failure", nicatDate(t, -time.Hour), "")
	assert.Contains(t, roundTrip(t, c, nicatUpdate("v-u", ``, rep, "U-2")), `code="1000"`)
	assert.Contains(t, roundTrip(t, c, contactInfo("v-u", "", "I-2")), `<verification:status s="failed"/>`)

	assert.Contains(t, roundTrip(t, c, contactUpdate("v-u", ``, "U-3")), `code="2003"`)
}

func TestNicatRejections(t *testing.T) {
	c := nicatConn(t, nicatCfg(t))
	d := nicatDate(t, -time.Hour)
	two := strings.Replace(nicatReport("create", "success", d, ""), `</verification:create>`,
		`<verification:report><verification:result>success</verification:result><verification:verificationDate>`+d+`</verification:verificationDate></verification:report></verification:create>`, 1)
	cases := []struct{ name, ext, code, rule string }{
		{"two", two, "2306", "[nicat.verification.report.single]"},
		{"future", nicatReport("create", "success", nicatDate(t, time.Second), ""), "2306", "[nicat.verification.date.notfuture]"},
		{"received", nicatReport("create", "success", d, ` receivedDate="`+d+`"`), "2306", "[nicat.verification.report.serverattrs]"},
		{"result", nicatReport("create", "maybe", d, ""), "2005", "[nicat.verification.result.values]"},
	}
	for i, tc := range cases {
		got := roundTrip(t, c, nicatCreate("v-r"+string(rune('a'+i)), tc.ext, "R-"+tc.name))
		assert.Contains(t, got, `code="`+tc.code+`"`, tc.name)
		assert.Contains(t, got, tc.rule, tc.name)
	}
}

func TestNicatStrictServices(t *testing.T) {
	cfg := nicatCfg(t)
	cfg.StrictServices = true
	addr := statefulAddr(t, cfg)
	d := nicatDate(t, -time.Hour)
	rep := nicatReport("create", "success", d, "")

	c := dialServer(t, addr)
	require.Contains(t, roundTrip(t, c, loginFull("reg-a", "pw", "", []string{conNS}, []string{nicatExt}, "L-1")), `code="1000"`)
	assert.Contains(t, roundTrip(t, c, nicatCreate("s-1", rep, "C-1")), `code="1000"`)
	assert.Contains(t, roundTrip(t, c, contactInfo("s-1", "", "I-1")), `<verification:infData`)

	c = dialServer(t, addr)
	require.Contains(t, roundTrip(t, c, loginFull("reg-a", "pw", "", []string{conNS}, nil, "L-2")), `code="1000"`)
	assert.Contains(t, roundTrip(t, c, nicatCreate("s-2", rep, "C-2")), `code="2103"`)
	got := roundTrip(t, c, contactInfo("s-1", "", "I-2"))
	assert.Contains(t, got, `code="1000"`)
	assert.NotContains(t, got, `verification:infData`)

	c = dialServer(t, addr)
	assert.Contains(t, roundTrip(t, c, loginFull("reg-a", "pw", "", []string{conNS}, []string{nicatURN}, "L-3")), `code="2307"`)
}

func TestNicatURNFormIgnoredWhenNotStrict(t *testing.T) {
	c := nicatConn(t, nicatCfg(t))
	ext := nicatReportNS(nicatURN, "create", "success", nicatDate(t, -time.Hour), "", "")
	assert.Contains(t, roundTrip(t, c, nicatCreate("u-1", ext, "C-1")), `code="1000"`)
	assert.Contains(t, roundTrip(t, c, contactInfo("u-1", "", "I-1")), `<verification:status s="none"/>`)
}

func TestGenericIgnoresNicatExtension(t *testing.T) {
	c := nicatConn(t, fixedCfg(t))
	ext := nicatReport("create", "success", nicatDate(t, -time.Hour), "")
	assert.Contains(t, roundTrip(t, c, nicatCreate("g-1", ext, "C-1")), `code="1000"`)
	assert.NotContains(t, roundTrip(t, c, contactInfo("g-1", "", "I-1")), `verification:infData`)
}
