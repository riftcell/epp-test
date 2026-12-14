//go:build unit

package eppsim

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	inxFee = "urn:ietf:params:xml:ns:epp:fee-1.0"
	inxDR  = "urn:org:domainrobot:ns:ext-1.0"
)

func inxCfg(t *testing.T) Config {
	cfg := fixedCfg(t)
	cfg.RegistryProfile = "internetx"
	return cfg
}

func inxFeeCheck(names ...string) (string, string) {
	var b strings.Builder
	for _, n := range names {
		b.WriteString("<domain:name>" + n + "</domain:name>")
	}
	return b.String(), `<fee:check xmlns:fee="` + inxFee + `"><fee:command name="create"/></fee:check>`
}

func inxDRExt(strict string) string {
	return `<domainrobot:contact xmlns:domainrobot="` + inxDR + `">` + strict + `</domainrobot:contact>`
}

func TestInternetxGreeting(t *testing.T) {
	g := dialServerRaw(t, startServer(t, New(inxCfg(t))))
	assert.Contains(t, g, `<svID>epp-mock internetx: documentation-based, not OT&amp;E-verified</svID>`)
	assert.Contains(t, g, `<extURI>`+inxFee+`</extURI>`)
	assert.Contains(t, g, `<extURI>`+inxDR+`</extURI>`)
}

func TestInternetxFeeCheckWire(t *testing.T) {
	c := connAs(t, statefulAddr(t, inxCfg(t)), "reg-a")
	body, ext := inxFeeCheck("example.com", "premium-shop.com")
	got := roundTrip(t, c, objCmdExt("domain", "check", body, ext, "F-1"))
	assert.Contains(t, got, `code="1000"`)
	assert.Contains(t, got, `<fee:chkData`)
	assert.Contains(t, got, `<fee:currency>EUR</fee:currency>`)
	assert.Contains(t, got, `<fee:class>premium</fee:class>`)
	assert.Contains(t, got, `<domain:chkData`)

	got = roundTrip(t, c, objCmd("domain", "check", body, "F-2"))
	assert.Contains(t, got, `code="1000"`)
	assert.NotContains(t, got, `fee:chkData`)

	got = roundTrip(t, c, objCmdExt("domain", "check", body, `<fee:check xmlns:fee="`+inxFee+`"><fee:currency>USD</fee:currency><fee:command name="create"/></fee:check>`, "F-3"))
	assert.Contains(t, got, `code="2306"`)
	assert.Contains(t, got, `[internetx.fee.currency]`)
}

func TestInternetxFeeStrictServices(t *testing.T) {
	cfg := inxCfg(t)
	cfg.StrictServices = true
	c := dialServer(t, statefulAddr(t, cfg))
	require.Contains(t, roundTrip(t, c, loginFull("reg-a", "pw", "", []string{domNS}, nil, "L-1")), `code="1000"`)
	body, ext := inxFeeCheck("example.com")
	assert.Contains(t, roundTrip(t, c, objCmdExt("domain", "check", body, ext, "F-1")), `code="2103"`)
}

func TestInternetxFixtureOverridesProfile(t *testing.T) {
	cfg := inxCfg(t)
	cfg.Fixtures = fixtureSet(t, `version: 1
fixtures:
  - name: exact-fee
    match:
      command: "domain:check"
      extensions: [urn:ietf:params:xml:ns:epp:fee-1.0]
    respond:
      code: 1000
      resData: '<fee:chkData xmlns:fee="urn:ietf:params:xml:ns:epp:fee-1.0"><fee:currency>EUR</fee:currency><fee:cd avail="1"><fee:objID>fixture-marker.com</fee:objID></fee:cd></fee:chkData>'
`)
	c := connAs(t, statefulAddr(t, cfg), "reg-a")
	body, ext := inxFeeCheck("example.com")
	got := roundTrip(t, c, objCmdExt("domain", "check", body, ext, "F-1"))
	assert.Contains(t, got, "fixture-marker.com")
	assert.NotContains(t, got, "<fee:fee>")
}

func TestInternetxContactStrictExtension(t *testing.T) {
	c := connAs(t, statefulAddr(t, inxCfg(t)), "reg-a")
	ok := inxDRExt(`<domainrobot:strict>true</domainrobot:strict>`)
	assert.Contains(t, roundTrip(t, c, objCmdExt("contact", "create", validContactBody("ix-1"), ok, "C-1")), `code="1000"`)
	bad := inxDRExt(`<domainrobot:strict>yes</domainrobot:strict>`)
	got := roundTrip(t, c, objCmdExt("contact", "create", validContactBody("ix-2"), bad, "C-2"))
	assert.Contains(t, got, `code="2005"`)
	assert.Contains(t, got, `[internetx.domainrobot.strict]`)
}

func TestInternetxContactGuessRules(t *testing.T) {
	c := connAs(t, statefulAddr(t, inxCfg(t)), "reg-a")
	noVoice := strings.Replace(validContactBody("ix-3"), `<contact:voice x="12">+49.301234567</contact:voice>`, "", 1)
	got := roundTrip(t, c, objCmd("contact", "create", noVoice, "C-1"))
	assert.Contains(t, got, `code="2003"`)
	assert.Contains(t, got, `[internetx.contact.voice.required]`)

	lowCC := strings.Replace(validContactBody("ix-4"), `<contact:cc>DE</contact:cc>`, `<contact:cc>de</contact:cc>`, 1)
	got = roundTrip(t, c, objCmd("contact", "create", lowCC, "C-2"))
	assert.Contains(t, got, `code="2306"`)
	assert.Contains(t, got, `[internetx.contact.cc.format]`)

	badMail := strings.Replace(validContactBody("ix-5"), `jane@example.com`, `a@b`, 1)
	got = roundTrip(t, c, objCmd("contact", "create", badMail, "C-3"))
	assert.Contains(t, got, `code="2306"`)
	assert.Contains(t, got, `[internetx.contact.email.format]`)

	assert.Contains(t, roundTrip(t, c, validContact("ix-6", "C-4")), `code="1000"`)
}

func TestGenericContactWithoutVoiceUnchanged(t *testing.T) {
	c := connAs(t, statefulAddr(t, fixedCfg(t)), "reg-a")
	noVoice := strings.Replace(validContactBody("g-1"), `<contact:voice x="12">+49.301234567</contact:voice>`, "", 1)
	assert.Contains(t, roundTrip(t, c, objCmd("contact", "create", noVoice, "C-1")), `code="1000"`)
}
