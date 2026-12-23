//go:build unit

package eppsim

import (
	"encoding/xml"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const wantContactInfo = `<contact:infData xmlns:contact="urn:ietf:params:xml:ns:contact-1.0"><contact:id>CID-1</contact:id><contact:roid>C1-MOCK</contact:roid><contact:status s="ok"/><contact:postalInfo type="int"><contact:name>Jane Doe</contact:name><contact:org>Example Org</contact:org><contact:addr><contact:street>1 Main St</contact:street><contact:city>Berlin</contact:city><contact:pc>10115</contact:pc><contact:cc>DE</contact:cc></contact:addr></contact:postalInfo><contact:voice x="12">+49.301234567</contact:voice><contact:email>jane@example.com</contact:email><contact:clID>reg-a</contact:clID><contact:crID>reg-a</contact:crID><contact:crDate>2026-01-15T10:00:00Z</contact:crDate><contact:authInfo><contact:pw>s3cret-pw</contact:pw></contact:authInfo></contact:infData>`

func TestContactLifecycle(t *testing.T) {
	c := connAs(t, statefulAddr(t, fixedCfg(t)), "reg-a")

	assert.Contains(t, roundTrip(t, c, contactCheck("CID-1", "K-1")), `<contact:id avail="1">CID-1</contact:id>`)
	got := roundTrip(t, c, validContact("CID-1", "C-1"))
	assert.Contains(t, got, `code="1000"`)
	assert.Contains(t, got, `<contact:id>CID-1</contact:id><contact:crDate>2026-01-15T10:00:00Z</contact:crDate>`)
	assert.Contains(t, roundTrip(t, c, contactCheck("CID-1", "K-2")), `<contact:id avail="0">CID-1</contact:id><contact:reason>In use</contact:reason>`)

	got = roundTrip(t, c, contactInfo("CID-1", "", "I-1"))
	assert.Contains(t, got, `code="1000"`)
	assert.Contains(t, got, wantContactInfo)

	got = roundTrip(t, c, contactUpdate("CID-1", `<contact:chg><contact:email>new@example.com</contact:email></contact:chg>`, "U-1"))
	assert.Contains(t, got, `code="1000"`)
	got = roundTrip(t, c, contactInfo("CID-1", "", "I-2"))
	assert.Contains(t, got, `<contact:email>new@example.com</contact:email>`)
	assert.Contains(t, got, `<contact:upID>reg-a</contact:upID>`)

	got = roundTrip(t, c, contactUpdate("CID-1", `<contact:chg><contact:postalInfo type="int"><contact:name>Jane Roe</contact:name></contact:postalInfo></contact:chg>`, "U-2"))
	assert.Contains(t, got, `code="1000"`)
	got = roundTrip(t, c, contactInfo("CID-1", "", "I-3"))
	assert.Contains(t, got, `<contact:name>Jane Roe</contact:name><contact:org>Example Org</contact:org>`)
	assert.Contains(t, got, `<contact:city>Berlin</contact:city>`)

	assert.Contains(t, roundTrip(t, c, validContact("CID-1", "C-2")), `code="2302"`)
	assert.Contains(t, roundTrip(t, c, objCmd("contact", "delete", `<contact:id>CID-1</contact:id>`, "X-1")), `code="1000"`)
	got = roundTrip(t, c, contactInfo("CID-1", "", "I-4"))
	assert.Contains(t, got, `code="2303"`)
	assert.Contains(t, got, `<epp:undef>CID-1</epp:undef>`)
	assert.Contains(t, roundTrip(t, c, contactCheck("CID-1", "K-3")), `avail="1"`)
}

func TestContactValidationWire(t *testing.T) {
	c := connAs(t, statefulAddr(t, fixedCfg(t)), "reg-a")

	got := roundTrip(t, c, objCmd("contact", "create", `<contact:id>CID-2</contact:id><contact:postalInfo type="int"><contact:name>J</contact:name><contact:addr><contact:city>B</contact:city><contact:cc>DE</contact:cc></contact:addr></contact:postalInfo>`, "V-1"))
	assert.Contains(t, got, `code="2003"`)
	assert.Contains(t, got, `<epp:undef>contact:email</epp:undef>`)

	bad := func(old, repl string) string {
		return objCmd("contact", "create", replaceOnce(validContactBody("CID-3"), old, repl), "V")
	}
	assert.Contains(t, roundTrip(t, c, bad(`<contact:cc>DE</contact:cc>`, `<contact:cc>DEU</contact:cc>`)), `code="2005"`)
	assert.Contains(t, roundTrip(t, c, bad(`+49.301234567`, `+49 30`)), `code="2005"`)
	assert.Contains(t, roundTrip(t, c, bad(`type="int"`, `type="xx"`)), `code="2001"`)
	assert.Contains(t, roundTrip(t, c, objCmd("contact", "create", validContactBody("ab"), "V-5")), `code="2005"`)

	require.Contains(t, roundTrip(t, c, validContact("CID-4", "V-6")), `code="1000"`)
	assert.Contains(t, roundTrip(t, c, contactUpdate("CID-4", `<contact:chg/>`, "V-7")), `code="2003"`)
}

func TestContactSponsorship(t *testing.T) {
	addr := statefulAddr(t, fixedCfg(t))
	a, b := connAs(t, addr, "reg-a"), connAs(t, addr, "reg-b")
	require.Contains(t, roundTrip(t, a, validContact("CID-1", "C-1")), `code="1000"`)

	assert.Contains(t, roundTrip(t, b, contactUpdate("CID-1", `<contact:chg><contact:email>x@example.com</contact:email></contact:chg>`, "U-1")), `code="2201"`)
	assert.Contains(t, roundTrip(t, b, objCmd("contact", "delete", `<contact:id>CID-1</contact:id>`, "X-1")), `code="2201"`)

	got := roundTrip(t, b, contactInfo("CID-1", "", "I-1"))
	assert.Contains(t, got, `code="1000"`)
	assert.NotContains(t, got, `<contact:authInfo>`)
	got = roundTrip(t, b, contactInfo("CID-1", "s3cret-pw", "I-2"))
	assert.Contains(t, got, `<contact:authInfo>`)
	assert.Contains(t, roundTrip(t, b, contactInfo("CID-1", "wrong", "I-3")), `code="2202"`)
}

func TestContactIDsCaseSensitive(t *testing.T) {
	c := connAs(t, statefulAddr(t, fixedCfg(t)), "reg-a")
	assert.Contains(t, roundTrip(t, c, validContact("ABC123", "C-1")), `code="1000"`)
	assert.Contains(t, roundTrip(t, c, validContact("abc123", "C-2")), `code="1000"`)
}

func TestContactEscaping(t *testing.T) {
	c := connAs(t, statefulAddr(t, fixedCfg(t)), "reg-a")
	body := replaceOnce(validContactBody("CID-1"), `Example Org`, `A&lt;b&gt;&amp;"c`)
	require.Contains(t, roundTrip(t, c, objCmd("contact", "create", body, "C-1")), `code="1000"`)
	got := roundTrip(t, c, contactInfo("CID-1", "", "I-1"))
	assert.Contains(t, got, `<contact:org>A&lt;b&gt;&amp;&#34;c</contact:org>`)
	var v struct{}
	require.NoError(t, xml.Unmarshal([]byte(got), &v))
}
