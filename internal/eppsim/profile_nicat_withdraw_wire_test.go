//go:build unit

package eppsim

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const nicatEPPNS = "http://www.nic.at/xsd/at-ext-epp-1.0"

// withdrawFrame builds the nic.at withdraw frame: the command element sits below extension.
func withdrawFrame(inner, clTRID string) string {
	return xmlDecl + `<epp xmlns="` + eppNS + `"><extension><command xmlns="` + nicatEPPNS + `"><withdraw>` +
		`<domain:withdraw xmlns:domain="` + nicatDomNS + `">` + inner + `</domain:withdraw></withdraw>` +
		`<clTRID>` + clTRID + `</clTRID></command></extension></epp>`
}

func withdrawOf(name, zd string) string {
	return `<domain:name>` + name + `</domain:name><domain:zd value="` + zd + `"/>`
}

func TestNicatWithdrawWire(t *testing.T) {
	addr := statefulAddr(t, profCfg(t, "nicat"))
	a := connAs(t, addr, "reg-a")
	got := roundTrip(t, a, withdrawFrame(withdrawOf("example.com", "1"), "W-1"))
	assert.Contains(t, got, `code="1000"`)
	assert.Contains(t, got, `<clTRID>W-1</clTRID>`)

	assert.Contains(t, roundTrip(t, a, domInfo("example.com", "", "", "I-1")), `code="2201"`)
	assert.Contains(t, roundTrip(t, a, domDelete("example.com", "D-1")), `code="2201"`)

	// The pseudo-registrar logs in like any clID (non-strict credentials) and sees the domain.
	p := connAs(t, addr, "nic.at")
	info := roundTrip(t, p, domInfo("example.com", "", "", "I-2"))
	assert.Contains(t, info, `code="1000"`)
	assert.Contains(t, info, `<domain:clID>nic.at</domain:clID>`)
}

func TestNicatWithdrawRefusals(t *testing.T) {
	addr := statefulAddr(t, profCfg(t, "nicat"))
	anon := dialServer(t, addr)
	assert.Contains(t, roundTrip(t, anon, withdrawFrame(withdrawOf("example.com", "0"), "W-0")), `code="2002"`)

	a := connAs(t, addr, "reg-a")
	b := connAs(t, addr, "reg-b")
	assert.Contains(t, roundTrip(t, b, withdrawFrame(withdrawOf("example.com", "0"), "W-1")), `code="2201"`)
	assert.Contains(t, roundTrip(t, a, withdrawFrame(withdrawOf("nope.com", "0"), "W-2")), `code="2303"`)
	assert.Contains(t, roundTrip(t, a, withdrawFrame(withdrawOf("example.com", "2"), "W-3")), `code="2005"`)
	assert.Contains(t, roundTrip(t, a, withdrawFrame(`<domain:name>example.com</domain:name>`, "W-4")), `code="2003"`)
	assert.Contains(t, roundTrip(t, a, withdrawFrame(`<domain:zd value="1"/>`, "W-5")), `code="2003"`)
	assert.Contains(t, roundTrip(t, a, domInfo("example.com", "", "", "I-1")), `code="1000"`, "refusals leave the domain alone")

	require.Contains(t, roundTrip(t, a, nicatDelete("example.com", nicatSched("expiration"), "D-1")), `code="1000"`)
	assert.Contains(t, roundTrip(t, a, withdrawFrame(withdrawOf("example.com", "0"), "W-6")), `code="2304"`)
}

func TestWithdrawFrameUnchangedElsewhere(t *testing.T) {
	for _, name := range []string{"generic", "eurid", "internetx"} {
		c := connAs(t, statefulAddr(t, profCfg(t, name)), "reg-a")
		got := roundTrip(t, c, withdrawFrame(withdrawOf("example.com", "1"), "W-1"))
		assert.Contains(t, got, `code="2001"`, name)
		assert.Contains(t, got, "no command element", name)
	}
}

func TestNicatWithdrawStrictServices(t *testing.T) {
	cfg := profCfg(t, "nicat")
	cfg.StrictServices = true
	addr := statefulAddr(t, cfg)
	c := dialServer(t, addr)
	require.Contains(t, roundTrip(t, c, loginFull("reg-a", "pw", "", []string{domNS}, []string{nicatEPPNS, nicatDomNS}, "L-1")), `code="1000"`)
	assert.Contains(t, roundTrip(t, c, withdrawFrame(withdrawOf("example.com", "0"), "W-1")), `code="1000"`)

	u := dialServer(t, addr)
	require.Contains(t, roundTrip(t, u, loginFull("reg-b", "pw", "", []string{domNS}, nil, "L-2")), `code="1000"`)
	assert.Contains(t, roundTrip(t, u, withdrawFrame(withdrawOf("example.com", "0"), "W-2")), `code="2103"`)
}
