//go:build unit

package eppsim

import (
	"encoding/xml"
	"net"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/internal/eppsim/fixture"
	"github.com/riftcell/epp-test/pkg/epp/frame"
	"github.com/riftcell/epp-test/pkg/fault"
)

func fixtureSetWarn(t *testing.T, yaml string) (*fixture.Set, []string) {
	t.Helper()
	set, warns, err := fixture.Parse("wire.yaml", []byte(yaml))
	require.NoError(t, err)
	return set, warns
}

func fixtureSet(t *testing.T, yaml string) *fixture.Set {
	t.Helper()
	set, warns := fixtureSetWarn(t, yaml)
	require.Empty(t, warns)
	return set
}

func fixtureAddr(t *testing.T, cfg Config, yaml string) (*Server, string) {
	t.Helper()
	cfg.Fixtures = fixtureSet(t, yaml)
	s := New(cfg)
	return s, startServer(t, s)
}

func TestFixtureOverridesAndFallsThrough(t *testing.T) {
	_, addr := fixtureAddr(t, Config{}, `version: 1
fixtures:
  - name: premium
    match: {command: "domain:info", id: "*.premium.example"}
    respond: {code: 2201}
`)
	c := loggedInConn(t, addr)
	got := roundTrip(t, c, domInfo("x.premium.example", "", "", "FX-1"))
	assert.Contains(t, got, `code="2201"`)
	assert.Contains(t, got, "<clTRID>FX-1</clTRID>")
	assert.Regexp(t, `<svTRID>mock-\d+</svTRID>`, got)
	assert.Contains(t, roundTrip(t, c, domInfo("x.example", "", "", "FX-2")), `code="2303"`)
}

func TestFixtureSequenceThenCore(t *testing.T) {
	_, addr := fixtureAddr(t, Config{}, `version: 1
fixtures:
  - name: retry
    match: {command: "domain:create"}
    responses:
      - {code: 2400}
      - {code: 2400}
`)
	c := loggedInConn(t, addr)
	ensureRegistrant(t, c)
	assert.Contains(t, roundTrip(t, c, domCreate("a.example", "S-1")), `code="2400"`)
	assert.Contains(t, roundTrip(t, c, domCreate("a.example", "S-2")), `code="2400"`)
	assert.Contains(t, roundTrip(t, c, domInfo("a.example", "", "", "S-3")), `code="2303"`)
	got := roundTrip(t, c, domCreate("a.example", "S-4"))
	assert.Contains(t, got, `code="1000"`)
	assert.Contains(t, got, "<domain:creData")
	assert.Contains(t, roundTrip(t, c, domInfo("a.example", "", "", "S-5")), `code="1000"`)
}

func TestFixtureWithoutEffectLeavesStateAlone(t *testing.T) {
	_, addr := fixtureAddr(t, Config{}, `version: 1
fixtures:
  - name: fake
    match: {command: "domain:create"}
    respond: {code: 1000}
`)
	c := loggedInConn(t, addr)
	ensureRegistrant(t, c)
	assert.Contains(t, roundTrip(t, c, domCreate("b.example", "N-1")), `code="1000"`)
	assert.Contains(t, roundTrip(t, c, domInfo("b.example", "", "", "N-2")), `code="2303"`)
}

func TestFixtureEffectCoreChangesState(t *testing.T) {
	_, addr := fixtureAddr(t, Config{}, `version: 1
fixtures:
  - name: fail-but-create
    match: {command: "domain:create"}
    effect: core
    respond: {code: 2400}
`)
	c := loggedInConn(t, addr)
	ensureRegistrant(t, c)
	assert.Contains(t, roundTrip(t, c, domCreate("c.example", "E-1")), `code="2400"`)
	assert.Contains(t, roundTrip(t, c, domInfo("c.example", "", "", "E-2")), `code="1000"`)
}

func TestFixtureEffectCoreRejectionLeavesStateUntouched(t *testing.T) {
	_, addr := fixtureAddr(t, Config{}, `version: 1
fixtures:
  - name: only-u
    match: {command: "domain:create", id: d.example, login: u}
    effect: core
    respond: {code: 2400}
`)
	other := dialServer(t, addr)
	require.Contains(t, roundTrip(t, other, loginAs("core-user", "p", "L-1")), `code="1000"`)
	ensureRegistrant(t, other)
	require.Contains(t, roundTrip(t, other, domCreate("d.example", "D-1")), `code="1000"`)

	c := loggedInConn(t, addr)
	ensureRegistrant(t, c)
	assert.Contains(t, roundTrip(t, c, domCreate("d.example", "D-2")), `code="2400"`)
	got := roundTrip(t, c, domInfo("d.example", "", "", "D-3"))
	assert.Contains(t, got, "<domain:clID>core-user</domain:clID>")
}

func TestFixturePollEffectCore(t *testing.T) {
	s, addr := fixtureAddr(t, Config{}, `version: 1
fixtures:
  - name: ack
    match: {command: poll}
    effect: core
    responses:
      - {code: 1000}
`)
	m, err := s.Enqueue("u", "hello", "")
	require.NoError(t, err)
	c := loggedInConn(t, addr)
	got := roundTrip(t, c, pollFrame("ack", m.ID, "PL-1"))
	assert.Contains(t, got, `code="1000"`)
	assert.Contains(t, roundTrip(t, c, pollFrame("req", "", "PL-2")), `code="1300"`)
}

func TestFixtureResetZeroesCounters(t *testing.T) {
	s, addr := fixtureAddr(t, Config{}, `version: 1
fixtures:
  - name: once
    match: {command: "domain:info"}
    responses:
      - {code: 2400}
`)
	probe := func() string {
		c := loggedInConn(t, addr)
		return roundTrip(t, c, domInfo("z.example", "", "", "R-1"))
	}
	assert.Contains(t, probe(), `code="2400"`)
	assert.Contains(t, probe(), `code="2303"`)
	require.NoError(t, s.Reset())
	assert.Contains(t, probe(), `code="2400"`)
	assert.Contains(t, probe(), `code="2303"`)
	require.NoError(t, s.ResetWithSeed(nil))
	assert.Contains(t, probe(), `code="2400"`)
}

func TestFixtureStatelessStartup(t *testing.T) {
	effect := fixtureSet(t, `version: 1
fixtures:
  - name: e
    match: {command: "domain:create"}
    effect: core
    respond: {code: 1000}
`)
	_, err := NewServer(Config{Mode: ModeStateless, Fixtures: effect})
	require.ErrorIs(t, err, ErrFixtureEffectStateless)

	login := fixtureSet(t, `version: 1
fixtures:
  - name: l
    match: {login: u}
    respond: {code: 1000}
`)
	_, err = NewServer(Config{Mode: ModeStateless, Fixtures: login})
	require.NoError(t, err)
}

const infoSeq2400 = `version: 1
fixtures:
  - name: seq
    match: {command: "domain:info"}
    responses:
      - {code: 2400}
      - {code: 2400}
`

func TestFixturePrecedenceFaultDisconnectBeatsFixture(t *testing.T) {
	p := fault.FaultProfile{PerOp: []fault.PerOpRule{{Match: "domain:info", Disconnect: true}}}
	require.NoError(t, p.ParseDurations())
	_, addr := fixtureAddr(t, Config{Profile: p}, `version: 1
fixtures:
  - name: all
    match: {command: "domain:info"}
    respond: {code: 2201}
`)
	c := loggedInConn(t, addr)
	require.NoError(t, writeTestFrame(c, domInfo("a.example", "", "", "P-1")))
	expectClosed(t, c)
}

func TestFixturePrecedenceMismatchBeatsFixture(t *testing.T) {
	p := fault.FaultProfile{FaultMismatch: "domain:create"}
	require.NoError(t, p.ParseDurations())
	_, addr := fixtureAddr(t, Config{Profile: p}, `version: 1
fixtures:
  - name: f
    match: {command: "domain:create"}
    respond: {code: 2400}
`)
	c := loggedInConn(t, addr)
	got := roundTrip(t, c, domCreate("m.example", "P-2"))
	assert.Contains(t, got, "mismatch-sentinel.example")
	assert.NotContains(t, got, `code="2400"`)
}

func TestFixturePrecedenceFaultDelayStillApplies(t *testing.T) {
	p := fault.FaultProfile{PerOp: []fault.PerOpRule{{Match: "domain:info", Delay: "150ms"}}}
	require.NoError(t, p.ParseDurations())
	_, addr := fixtureAddr(t, Config{Profile: p}, `version: 1
fixtures:
  - name: f
    match: {command: "domain:info"}
    respond: {code: 2201}
`)
	c := loggedInConn(t, addr)
	start := time.Now()
	got := roundTrip(t, c, domInfo("a.example", "", "", "P-3"))
	assert.Contains(t, got, `code="2201"`)
	assert.GreaterOrEqual(t, time.Since(start), 150*time.Millisecond)
}

func TestFixturePrecedenceGuardsBeatFixtures(t *testing.T) {
	_, addr := fixtureAddr(t, Config{Limits: Limits{MaxCheckNames: 2}}, `version: 1
fixtures:
  - name: all
    match: {command: "*"}
    respond: {code: 2201}
`)
	pre := dialServer(t, addr)
	assert.Contains(t, roundTrip(t, pre, domInfo("a.example", "", "", "G-1")), `code="2002"`)
	assert.Contains(t, roundTrip(t, pre, helloFrame()), "<greeting>")

	c := loggedInConn(t, addr)
	three := objCmd("domain", "check", "<domain:name>a.example</domain:name><domain:name>b.example</domain:name><domain:name>c.example</domain:name>", "G-2")
	assert.Contains(t, roundTrip(t, c, three), `code="2306"`)
	assert.Contains(t, roundTrip(t, c, helloFrame()), "<greeting>")
	assert.Contains(t, roundTrip(t, c, logoutFrame("G-3")), `code="1500"`)
}

func TestFixturePrecedenceExhaustedFallsToCore(t *testing.T) {
	_, addr := fixtureAddr(t, Config{}, `version: 1
fixtures:
  - name: seq
    match: {command: "domain:create"}
    responses:
      - {code: 2400}
      - {code: 2400}
`)
	c := loggedInConn(t, addr)
	ensureRegistrant(t, c)
	roundTrip(t, c, domCreate("x.example", "X-1"))
	roundTrip(t, c, domCreate("x.example", "X-2"))
	got := roundTrip(t, c, domCreate("x.example", "X-3"))
	assert.Contains(t, got, "<domain:creData")
}

func TestFixtureFirstMatchWins(t *testing.T) {
	_, addr := fixtureAddr(t, Config{}, `version: 1
fixtures:
  - name: f1
    match: {command: "domain:info"}
    respond: {code: 2201}
  - name: f2
    match: {command: "domain:*"}
    respond: {code: 2400}
`)
	c := loggedInConn(t, addr)
	assert.Contains(t, roundTrip(t, c, domInfo("a.example", "", "", "W-1")), `code="2201"`)
	assert.Contains(t, roundTrip(t, c, domCheck("a.example", "W-2")), `code="2400"`)
}

func TestFixtureLoginKey(t *testing.T) {
	_, addr := fixtureAddr(t, Config{}, `version: 1
fixtures:
  - name: b-only
    match: {command: "domain:info", login: reg-b}
    respond: {code: 2201}
`)
	a := dialServer(t, addr)
	require.Contains(t, roundTrip(t, a, loginAs("reg-a", "p", "L-1")), `code="1000"`)
	assert.Contains(t, roundTrip(t, a, domInfo("a.example", "", "", "L-2")), `code="2303"`)
	b := dialServer(t, addr)
	require.Contains(t, roundTrip(t, b, loginAs("reg-b", "p", "L-3")), `code="1000"`)
	assert.Contains(t, roundTrip(t, b, domInfo("a.example", "", "", "L-4")), `code="2201"`)
}

func TestFixtureExtensionsKey(t *testing.T) {
	_, addr := fixtureAddr(t, Config{}, `version: 1
fixtures:
  - name: fee
    match:
      command: "domain:check"
      id: "*.premium.example"
      extensions: [urn:ietf:params:xml:ns:fee-0.9]
    respond:
      code: 1000
      resData: '<domain:chkData xmlns:domain="urn:ietf:params:xml:ns:domain-1.0"><domain:cd><domain:name avail="0">fixture-marker.premium.example</domain:name></domain:cd></domain:chkData>'
`)
	c := loggedInConn(t, addr)
	names := "<domain:name>a.example</domain:name><domain:name>b.premium.example</domain:name>"
	ext := `<fee:check xmlns:fee="urn:ietf:params:xml:ns:fee-0.9"/>`
	got := roundTrip(t, c, objCmdExt("domain", "check", names, ext, "X-1"))
	assert.Contains(t, got, "fixture-marker.premium.example")
	got = roundTrip(t, c, objCmd("domain", "check", names, "X-2"))
	assert.NotContains(t, got, "fixture-marker")
	assert.Contains(t, got, "<domain:chkData")
}

func TestFixtureOccurrenceKey(t *testing.T) {
	_, addr := fixtureAddr(t, Config{}, `version: 1
fixtures:
  - name: second
    match: {command: "domain:info", occurrence: 2}
    respond: {code: 2400}
`)
	c := loggedInConn(t, addr)
	assert.Contains(t, roundTrip(t, c, domInfo("a.example", "", "", "O-1")), `code="2303"`)
	assert.Contains(t, roundTrip(t, c, domInfo("a.example", "", "", "O-2")), `code="2400"`)
	assert.Contains(t, roundTrip(t, c, domInfo("a.example", "", "", "O-3")), `code="2303"`)
}

func TestFixtureCountingIndependentOfWinner(t *testing.T) {
	_, addr := fixtureAddr(t, Config{}, `version: 1
fixtures:
  - name: f1
    match: {command: "domain:info", id: a.example}
    respond: {code: 2201}
  - name: f2
    match: {command: "domain:info", occurrence: 2}
    respond: {code: 2400}
`)
	c := loggedInConn(t, addr)
	assert.Contains(t, roundTrip(t, c, domInfo("a.example", "", "", "C-1")), `code="2201"`)
	assert.Contains(t, roundTrip(t, c, domInfo("b.example", "", "", "C-2")), `code="2400"`)
}

func TestFixtureTemplatesEscaped(t *testing.T) {
	cfg := Config{ClockStart: time.Date(2026, 1, 15, 10, 0, 0, 0, time.UTC)}
	_, addr := fixtureAddr(t, cfg, `version: 1
fixtures:
  - name: t
    match: {command: "domain:info"}
    respond:
      code: 1000
      msg: 'echo {{clTRID}} {{req "id"}} {{now}}'
      resData: '<x:v xmlns:x="urn:x">{{svTRID}}</x:v>'
`)
	c := loggedInConn(t, addr)
	got := roundTrip(t, c, domInfo("q&amp;r.example", "", "", "a&lt;b&amp;c"))
	assert.Contains(t, got, "echo a&lt;b&amp;c q&amp;r.example 2026-01-15T10:00:00Z")
	sv := regexp.MustCompile(`<svTRID>([^<]*)</svTRID>`).FindStringSubmatch(got)
	require.Len(t, sv, 2)
	assert.Contains(t, got, `<x:v xmlns:x="urn:x">`+sv[1]+`</x:v>`)
	require.NoError(t, xml.Unmarshal([]byte(got), new(struct{ XMLName xml.Name })))
}

func TestFixtureRawBodyVerbatim(t *testing.T) {
	const body = `<?xml version="1.0" encoding="UTF-8"?><epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><response><result code="1000"><msg>raw</msg></result><trID><svTRID>fixed-1</svTRID></trID></response></epp>`
	set, warns := fixtureSetWarn(t, "version: 1\nfixtures:\n  - name: raw\n    match: {command: \"domain:info\"}\n    respond:\n      xml: |\n        "+body+"\n")
	require.Len(t, warns, 1)
	assert.Contains(t, warns[0], "sent verbatim")
	s := New(Config{Fixtures: set})
	addr := startServer(t, s)
	c := loggedInConn(t, addr)
	got := roundTrip(t, c, domInfo("a.example", "", "", "V-1"))
	assert.Equal(t, strings.TrimSpace(body), strings.TrimSpace(got))
	next := roundTrip(t, c, domCheck("a.example", "V-2"))
	assert.Contains(t, next, "<svTRID>mock-2</svTRID>") // mock-1 was the login; the raw body consumed none
}

func TestFixtureRawBodyPlaceholders(t *testing.T) {
	_, addr := fixtureAddr(t, Config{}, `version: 1
fixtures:
  - name: raw
    match: {command: "domain:info"}
    respond:
      xml: |
        <?xml version="1.0" encoding="UTF-8"?><epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><response><result code="1000"><msg>raw</msg></result><trID><clTRID>{{clTRID}}</clTRID><svTRID>{{svTRID}}</svTRID></trID></response></epp>
`)
	c := loggedInConn(t, addr)
	got := roundTrip(t, c, domInfo("a.example", "", "", "RB-1"))
	assert.Contains(t, got, "<clTRID>RB-1</clTRID>")
	assert.Regexp(t, `<svTRID>mock-\d+</svTRID>`, got)
}

func TestFixtureDelay(t *testing.T) {
	_, addr := fixtureAddr(t, Config{}, `version: 1
fixtures:
  - name: slow
    match: {command: "domain:info"}
    respond: {code: 1000, delay: 150ms}
`)
	c := loggedInConn(t, addr)
	start := time.Now()
	assert.Contains(t, roundTrip(t, c, domInfo("a.example", "", "", "D-1")), `code="1000"`)
	assert.GreaterOrEqual(t, time.Since(start), 150*time.Millisecond)
}

func TestFixtureScopeGlobal(t *testing.T) {
	_, addr := fixtureAddr(t, Config{StateScope: ScopeGlobal}, infoSeq2400)
	const n = 8
	conns := make([]net.Conn, n)
	for i := range conns {
		conns[i] = loggedInConn(t, addr)
	}
	var mu sync.Mutex
	hits := 0
	var wg sync.WaitGroup
	for _, c := range conns {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got, err := tryRoundTrip(c, domInfo("a.example", "", "", "SG-1"))
			assert.NoError(t, err)
			if strings.Contains(got, `code="2400"`) {
				mu.Lock()
				hits++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	assert.Equal(t, 2, hits)
}

func TestFixtureScopeRegistrar(t *testing.T) {
	_, addr := fixtureAddr(t, Config{StateScope: ScopeRegistrar}, infoSeq2400)
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c, err := dialLogin(addr, "reg-"+strconv.Itoa(i))
			if !assert.NoError(t, err) {
				return
			}
			defer c.Close() //nolint:errcheck // test cleanup
			for k, want := range []string{"2400", "2400", "2303"} {
				got, err := tryRoundTrip(c, domInfo("a.example", "", "", "SR-"+strconv.Itoa(k)))
				assert.NoError(t, err)
				assert.Contains(t, got, `code="`+want+`"`)
			}
		}()
	}
	wg.Wait()
}

func TestFixtureScopeConnection(t *testing.T) {
	_, addr := fixtureAddr(t, Config{StateScope: ScopeConnection}, infoSeq2400)
	a, b := loggedInConn(t, addr), loggedInConn(t, addr)
	for k, want := range []string{"2400", "2400", "2303"} {
		assert.Contains(t, roundTrip(t, a, domInfo("a.example", "", "", "SCA-"+strconv.Itoa(k))), `code="`+want+`"`)
	}
	for k, want := range []string{"2400", "2400", "2303"} {
		assert.Contains(t, roundTrip(t, b, domInfo("a.example", "", "", "SCB-"+strconv.Itoa(k))), `code="`+want+`"`)
	}
}

// writeTestFrame writes one request frame without reading a reply.
func writeTestFrame(c net.Conn, req string) error { return frame.WriteFrame(c, []byte(req)) }

// tryRoundTrip is roundTrip for goroutines: it returns the error instead of failing the test.
func tryRoundTrip(c net.Conn, req string) (string, error) {
	if err := frame.WriteFrame(c, []byte(req)); err != nil {
		return "", err //nolint:wrapcheck // test helper
	}
	if err := c.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
		return "", err //nolint:wrapcheck // test helper
	}
	b, err := frame.ReadFrame(c)
	return string(b), err //nolint:wrapcheck // test helper
}

// dialLogin connects and logs in as id without touching testing.T.
func dialLogin(addr, id string) (net.Conn, error) {
	c, err := net.Dial("tcp", addr)
	if err != nil {
		return nil, err //nolint:wrapcheck // test helper
	}
	if _, err := frame.ReadFrame(c); err != nil { // greeting
		_ = c.Close()
		return nil, err //nolint:wrapcheck // test helper
	}
	if _, err := tryRoundTrip(c, loginAs(id, "p", "DL-1")); err != nil {
		_ = c.Close()
		return nil, err
	}
	return c, nil
}
