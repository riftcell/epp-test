//go:build unit

package eppsim

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/pkg/fault"
)

func statelessFixtureAddr(t *testing.T, yaml string, p fault.FaultProfile) string {
	t.Helper()
	require.NoError(t, p.ParseDurations())
	set, _ := fixtureSetWarn(t, yaml)
	return startServer(t, New(Config{Mode: ModeStateless, Fixtures: set, Profile: p}))
}

func TestStatelessFixtureOverridesAndFallsThrough(t *testing.T) {
	addr := statelessFixtureAddr(t, `version: 1
fixtures:
  - name: gone
    match: {command: "domain:info"}
    respond: {code: 2303, msg: "gone & <away>"}
`, fault.FaultProfile{})
	c := dialServer(t, addr)
	got := roundTrip(t, c, domInfo("a.example", "", "", "SL-1"))
	assert.Contains(t, got, `code="2303"`)
	assert.Contains(t, got, "<msg>gone &amp; &lt;away&gt;</msg>")
	assert.Contains(t, got, "<clTRID>SL-1</clTRID>")
	assert.Contains(t, roundTrip(t, c, domCreate("a.example", "SL-2")), `code="1000"`)
}

func TestStatelessFixtureSequenceFallsThrough(t *testing.T) {
	addr := statelessFixtureAddr(t, `version: 1
fixtures:
  - name: seq
    match: {command: "domain:check"}
    responses:
      - {code: 2400}
`, fault.FaultProfile{})
	c := dialServer(t, addr)
	assert.Contains(t, roundTrip(t, c, domCheck("a.example", "SQ-1")), `code="2400"`)
	got := roundTrip(t, c, domCheck("a.example", "SQ-2"))
	assert.Contains(t, got, `code="1000"`)
	assert.Contains(t, got, "chkData")
}

func TestStatelessFixtureRawTemplate(t *testing.T) {
	addr := statelessFixtureAddr(t, `version: 1
fixtures:
  - name: raw
    match: {command: "domain:info"}
    respond:
      xml: '<epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><response><result code="1000"><msg>raw</msg></result><trID><clTRID>{{clTRID}}</clTRID><svTRID>X</svTRID></trID></response></epp>'
`, fault.FaultProfile{})
	c := dialServer(t, addr)
	got := roundTrip(t, c, domInfo("a.example", "", "", "RW-1"))
	assert.Contains(t, got, "<msg>raw</msg>")
	assert.Contains(t, got, "<clTRID>RW-1</clTRID>")
}

func TestStatelessFixtureNeverAppliesToSessionFrames(t *testing.T) {
	addr := statelessFixtureAddr(t, `version: 1
fixtures:
  - name: all
    match: {}
    respond: {code: 2400}
`, fault.FaultProfile{})
	c := dialServer(t, addr)
	assert.Contains(t, roundTrip(t, c, helloFrame()), "<greeting>")
	assert.Contains(t, roundTrip(t, c, loginFrame("SS-1")), `code="1000"`)
	assert.Contains(t, roundTrip(t, c, domInfo("a.example", "", "", "SS-2")), `code="2400"`)
	assert.Contains(t, roundTrip(t, c, logoutFrame("SS-3")), `code="1500"`)
}

func TestStatelessFixtureMismatchWins(t *testing.T) {
	addr := statelessFixtureAddr(t, `version: 1
fixtures:
  - name: cre
    match: {command: "domain:create"}
    respond: {code: 2400}
`, fault.FaultProfile{FaultMismatch: "domain:create"})
	c := dialServer(t, addr)
	got := roundTrip(t, c, domCreate("a.example", "MM-1"))
	assert.Contains(t, got, "mismatch-sentinel.example")
	assert.NotContains(t, got, `code="2400"`)
}

func TestStatelessFixtureCheckCapWins(t *testing.T) {
	set, _ := fixtureSetWarn(t, `version: 1
fixtures:
  - name: chk
    match: {command: "domain:check"}
    respond: {code: 2400}
`)
	addr := startServer(t, New(Config{Mode: ModeStateless, Fixtures: set, Limits: Limits{MaxCheckNames: 3}}))
	c := dialServer(t, addr)
	assert.Contains(t, roundTrip(t, c, checkFrames(4)["domain:"]), policyErr)
}

func TestStatelessFixtureLoginMatchNeverMatches(t *testing.T) {
	set, warns := fixtureSetWarn(t, `version: 1
fixtures:
  - name: usr
    match: {command: "domain:info", login: u}
    respond: {code: 2400}
`)
	_ = warns
	addr := startServer(t, New(Config{Mode: ModeStateless, Fixtures: set}))
	c := dialServer(t, addr)
	assert.Contains(t, roundTrip(t, c, loginAs("u", "p", "LG-1")), `code="1000"`)
	assert.NotContains(t, roundTrip(t, c, domInfo("a.example", "", "", "LG-2")), `code="2400"`)
}
