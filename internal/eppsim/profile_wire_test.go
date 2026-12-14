//go:build unit

package eppsim

import (
	"regexp"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/internal/eppsim/profile"
)

const nicatExt = "http://www.nic.at/xsd/at-ext-verification-1.0"

const profSeedYAML = `
contacts:
  - id: regc1
    clID: reg-a
    postalInfo:
      - type: int
        name: Test
        addr: {city: Berlin, cc: DE}
    email: a@example.com
domains:
  - name: example.com
    clID: reg-a
    registrant: regc1
    authInfo: pw-ex
`

func profCfg(t *testing.T, name string) Config {
	t.Helper()
	cfg := fixedCfg(t)
	cfg.RegistryProfile = name
	cfg.Seed = mustSeed(t, profSeedYAML)
	cfg.TransferWindow = 15 * time.Second
	return cfg
}

func TestCheckProfile(t *testing.T) {
	_, err := CheckProfile("nicat", ModeStateless)
	require.ErrorIs(t, err, ErrProfileStateless)
	assert.EqualError(t, err, "profile nicat requires --mode=stateful")
	_, err = CheckProfile("generic", ModeStateless)
	require.NoError(t, err)
	_, err = CheckProfile("", ModeStateful)
	require.NoError(t, err)
	_, err = CheckProfile("foo", ModeStateful)
	require.ErrorIs(t, err, profile.ErrUnknown)

	_, err = NewServer(Config{RegistryProfile: "nicat", Mode: ModeStateless})
	require.ErrorIs(t, err, ErrProfileStateless)
	_, err = NewServer(Config{RegistryProfile: "x"})
	require.ErrorIs(t, err, profile.ErrUnknown)
}

func TestProfileGreeting(t *testing.T) {
	g := dialServerRaw(t, startServer(t, New(Config{RegistryProfile: "nicat"})))
	assert.Contains(t, g, `<svID>epp-mock nicat: documentation-based, not OT&amp;E-verified</svID>`)
	assert.Contains(t, g, `<extURI>`+secDNSNS+`</extURI><extURI>`+nicatExt+`</extURI>`)

	g = dialServerRaw(t, startServer(t, New(Config{RegistryProfile: "nicat", RGP: true})))
	assert.Contains(t, g, `<extURI>`+secDNSNS+`</extURI><extURI>urn:ietf:params:xml:ns:rgp-1.0</extURI><extURI>`+nicatExt+`</extURI>`)

	g = dialServerRaw(t, startServer(t, New(Config{RegistryProfile: "eurid"})))
	for _, u := range []string{"contact-ext-1.3", "domain-ext-2.4", "nsgroup-1.1", "homoglyph-1.0", "dnsQuality-2.0"} {
		assert.Contains(t, g, "urn:ietf:params:xml:ns:"+u)
	}

	g = dialServerRaw(t, startServer(t, New(Config{RegistryProfile: "internetx"})))
	assert.Contains(t, g, "urn:ietf:params:xml:ns:epp:fee-1.0")
	assert.Contains(t, g, "urn:org:domainrobot:ns:ext-1.0")

	s := New(Config{})
	g = dialServerRaw(t, startServer(t, s))
	assert.Contains(t, g, `<svID>Mock EPP Server</svID>`)
}

func TestProfileStrictNegotiation(t *testing.T) {
	login := loginFull("reg-a", "pw", "", []string{domNS}, []string{nicatExt}, "L-1")
	cfg := Config{StrictServices: true}
	c := dialServer(t, statefulAddr(t, cfg))
	assert.Contains(t, roundTrip(t, c, login), `code="2307"`)

	cfg.RegistryProfile = "nicat"
	c = dialServer(t, statefulAddr(t, cfg))
	assert.Contains(t, roundTrip(t, c, login), `code="1000"`)
}

func TestProfileNicatImmediateTransfer(t *testing.T) {
	_, _, conn := transferFixture(t, profCfg(t, "nicat"))
	a, b := conn("reg-a"), conn("reg-b")
	assert.Contains(t, b(domTransfer("example.com", "request", "", "", "", "X-1")), `code="2003"`)
	assert.Contains(t, b(domTransfer("example.com", "request", "bad", "", "", "X-2")), `code="2202"`)
	got := b(domTransfer("example.com", "request", "pw-ex", "", "", "X-3"))
	assert.Contains(t, got, `code="1000"`)
	assert.Contains(t, got, `<domain:trStatus>serverApproved</domain:trStatus>`)
	assert.Contains(t, b(domInfo("example.com", "", "", "I-1")), `<domain:clID>reg-b</domain:clID>`)
	assert.Contains(t, a(pollFrame("req", "", "P-1")), `Transfer auto-approved.`)
}

func TestProfileNicatExplicitWindowStaysPending(t *testing.T) {
	cfg := profCfg(t, "nicat")
	cfg.TransferWindowExplicit = true
	_, _, conn := transferFixture(t, cfg)
	b := conn("reg-b")
	got := b(domTransfer("example.com", "request", "pw-ex", "", "", "X-1"))
	assert.Contains(t, got, `code="1001"`)
	assert.Contains(t, got, `<domain:trStatus>pending</domain:trStatus>`)
}

func TestProfileEuridAuthInfoTTL(t *testing.T) {
	const reason = "[eurid.authinfo.ttl]"
	s, _, conn2 := transferFixture(t, profCfg(t, "eurid"))
	b := conn2("reg-b")
	_, err := s.Advance(960*time.Hour - time.Second)
	require.NoError(t, err)
	assert.Contains(t, b(domTransfer("example.com", "request", "pw-ex", "", "", "X-1")), `code="1001"`)

	s2, _, conn3 := transferFixture(t, profCfg(t, "eurid"))
	b = conn3("reg-b")
	_, err = s2.Advance(960 * time.Hour)
	require.NoError(t, err)
	got := b(domTransfer("example.com", "request", "pw-ex", "", "", "X-2"))
	assert.Contains(t, got, `code="2202"`)
	assert.Regexp(t, regexp.QuoteMeta(`<extValue>`)+`.*`+regexp.QuoteMeta(reason), got)
}

func TestProfileInfoAndNotes(t *testing.T) {
	s := New(profCfg(t, "nicat"))
	p, err := profile.Get("nicat")
	require.NoError(t, err)
	assert.Equal(t, p.Info(), s.ProfileInfo())
	assert.Contains(t, s.ProfileNotes(), "profile=nicat: set transfer=immediate (profile default)")

	cfg := profCfg(t, "nicat")
	cfg.TransferWindowExplicit = true
	assert.Contains(t, New(cfg).ProfileNotes(), "profile=nicat: transfer=immediate overridden by user (--transfer-window=15s)")
	assert.Contains(t, New(profCfg(t, "eurid")).ProfileNotes(), "profile=eurid: set auth-info-ttl=960h0m0s (profile default)")
	assert.Empty(t, New(profCfg(t, "generic")).ProfileNotes())
}

var profSvTRIDRe = regexp.MustCompile(`<svTRID>[^<]*</svTRID>`)

// genericRun runs the same contact and check commands on a server and returns the normalised responses.
func genericRun(t *testing.T, name string) []string {
	t.Helper()
	cfg := profCfg(t, name)
	c := connAs(t, statefulAddr(t, cfg), "reg-a")
	var out []string
	for _, req := range []string{
		validContact("c-new", "G-1"),
		objCmd("contact", "info", "<contact:id>c-new</contact:id>", "G-2"),
		objCmd("contact", "update", "<contact:id>c-new</contact:id><contact:chg><contact:email>x@example.com</contact:email></contact:chg>", "G-3"),
		domCheck("example.com", "G-4"),
	} {
		out = append(out, profSvTRIDRe.ReplaceAllString(roundTrip(t, c, req), ""))
	}
	return out
}

func TestGenericAndEmptyProfileIdentical(t *testing.T) {
	assert.Equal(t, genericRun(t, ""), genericRun(t, "generic"))
}

func TestProfileFixtureWinsOverHook(t *testing.T) {
	cfg := profCfg(t, "internetx")
	_, addr := fixtureAddr(t, cfg, `version: 1
fixtures:
  - name: chk
    match: {command: "domain:check"}
    respond: {code: 2400}
`)
	c := connAs(t, addr, "reg-a")
	assert.Contains(t, roundTrip(t, c, domCheck("example.com", "F-1")), `code="2400"`)
}
