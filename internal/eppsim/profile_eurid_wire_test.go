//go:build unit

package eppsim

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	euridContactExtNS = "urn:ietf:params:xml:ns:contact-ext-1.3"
	euridSeedYAML     = profSeedYAML + `  - name: other.com
    clID: reg-a
    registrant: regc1
    authInfo: pw-ot
`
)

var euridURIs = []string{
	"urn:ietf:params:xml:ns:contact-ext-1.3",
	"urn:ietf:params:xml:ns:domain-ext-2.4",
	"urn:ietf:params:xml:ns:nsgroup-1.1",
	"urn:ietf:params:xml:ns:homoglyph-1.0",
	"urn:ietf:params:xml:ns:dnsQuality-2.0",
}

func euridCfg(t *testing.T) Config {
	t.Helper()
	cfg := profCfg(t, "eurid")
	cfg.Seed = mustSeed(t, euridSeedYAML)
	return cfg
}

func euridContactExt(typ string) string {
	return `<contact-ext:create xmlns:contact-ext="` + euridContactExtNS + `"><contact-ext:type>` + typ + `</contact-ext:type></contact-ext:create>`
}

func euridCreate(id, ext, clTRID string) string {
	return objCmdExt("contact", "create", validContactBody(id), ext, clTRID)
}

func TestEuridGreeting(t *testing.T) {
	g := dialServerRaw(t, startServer(t, New(Config{RegistryProfile: "eurid"})))
	assert.Contains(t, g, `<svID>epp-mock eurid: documentation-based, not OT&amp;E-verified</svID>`)
	want := `<extURI>` + secDNSNS + `</extURI>`
	for _, u := range euridURIs {
		want += `<extURI>` + u + `</extURI>`
	}
	assert.Contains(t, g, want)
}

func TestEuridContactTypeWire(t *testing.T) {
	c := connAs(t, statefulAddr(t, euridCfg(t)), "reg-a")
	got := roundTrip(t, c, validContact("e-1", "C-1"))
	assert.Contains(t, got, `code="2003"`)
	assert.Contains(t, got, "[eurid.contact.type] contact-ext type is required")

	assert.Contains(t, roundTrip(t, c, euridCreate("e-2", euridContactExt("tech"), "C-2")), `code="1000"`)

	got = roundTrip(t, c, euridCreate("e-3", euridContactExt("admin"), "C-3"))
	assert.Contains(t, got, `code="2306"`)
	assert.Contains(t, got, "[eurid.contact.type] contact-ext type must be registrant, billing, tech or onsite")
}

func TestEuridStrictServices(t *testing.T) {
	cfg := euridCfg(t)
	cfg.StrictServices = true
	c := dialServer(t, statefulAddr(t, cfg))
	require.Contains(t, roundTrip(t, c, loginFull("reg-a", "pw", "", []string{conNS}, euridURIs, "L-1")), `code="1000"`)
	assert.Contains(t, roundTrip(t, c, euridCreate("e-s", euridContactExt("billing"), "C-1")), `code="1000"`)
}

func TestEuridAuthInfoTTLWire(t *testing.T) {
	s, _, conn := transferFixture(t, euridCfg(t))
	a, b := conn("reg-a"), conn("reg-b")

	// other.com: sponsor sets a fresh authInfo at +900h, so +960h is only 60h later.
	_, err := s.Advance(900 * time.Hour)
	require.NoError(t, err)
	require.Contains(t, a(domUpdate("other.com", `<domain:chg><domain:authInfo><domain:pw>pw-new</domain:pw></domain:authInfo></domain:chg>`, "U-1")), `code="1000"`)
	_, err = s.Advance(60 * time.Hour)
	require.NoError(t, err)

	got := b(domTransfer("example.com", "request", "pw-ex", "", "", "X-1"))
	assert.Contains(t, got, `code="2202"`)
	assert.Regexp(t, regexp.QuoteMeta(`<extValue>`)+`.*`+regexp.QuoteMeta("[eurid.authinfo.ttl]"), got)

	got = b(domTransfer("other.com", "request", "pw-new", "", "", "X-2"))
	assert.Contains(t, got, `code="1001"`)
}

func TestEuridCompletedTransferRestartsTTL(t *testing.T) {
	s, _, conn := transferFixture(t, euridCfg(t))
	a, b := conn("reg-a"), conn("reg-b")

	_, err := s.Advance(30 * 24 * time.Hour)
	require.NoError(t, err)
	require.Contains(t, b(domTransfer("example.com", "request", "pw-ex", "", "", "X-1")), `code="1001"`)
	require.Contains(t, a(domTransfer("example.com", "approve", "", "", "", "X-2")), `code="1000"`)

	// The transfer generated a new authInfo; the new sponsor reads it.
	info := b(domInfo("example.com", "", "", "I-1"))
	m := regexp.MustCompile(`<domain:pw>([^<]+)</domain:pw>`).FindStringSubmatch(info)
	require.NotNil(t, m, info)

	// 69 days after load, 39 after the completed transfer: still valid.
	_, err = s.Advance(39 * 24 * time.Hour)
	require.NoError(t, err)
	got := a(domTransfer("example.com", "request", m[1], "", "", "X-3"))
	assert.Contains(t, got, `code="1001"`, got)
}

func TestEuridGenericUnaffected(t *testing.T) {
	cfg := euridCfg(t)
	cfg.RegistryProfile = ""
	s, _, conn := transferFixture(t, cfg)
	a, b := conn("reg-a"), conn("reg-b")
	assert.Contains(t, a(validContact("g-1", "C-1")), `code="1000"`)
	_, err := s.Advance(960 * time.Hour)
	require.NoError(t, err)
	got := b(domTransfer("example.com", "request", "pw-ex", "", "", "X-1"))
	assert.Contains(t, got, `code="1001"`)
	assert.False(t, strings.Contains(got, "eurid"))
}
