//go:build unit

package eppsim

import (
	"encoding/xml"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/pkg/epp/frame"
	"github.com/riftcell/epp-test/pkg/fault"
)

const wiringStart = "2026-01-15T10:00:00Z"

func fixedCfg(t *testing.T) Config {
	t.Helper()
	ts, err := time.Parse(time.RFC3339, wiringStart)
	require.NoError(t, err)
	return Config{ClockStart: ts, RandSeed: 42}
}

func domCheck(name, clTRID string) string {
	return objCmd("domain", "check", "<domain:name>"+name+"</domain:name>", clTRID)
}

func connAs(t *testing.T, addr, clID string) net.Conn {
	t.Helper()
	c := dialServer(t, addr)
	require.Contains(t, roundTrip(t, c, loginAs(clID, "pw", "L-"+clID)), `code="1000"`)
	return c
}

func TestDomainCreateStateful(t *testing.T) {
	c := connAs(t, statefulAddr(t, fixedCfg(t)), "reg-a")
	ensureRegistrant(t, c)

	got := roundTrip(t, c, domCreate("example.com", "C-1"))
	assert.Contains(t, got, `code="1000"`)
	assert.Contains(t, got, `<domain:name>example.com</domain:name><domain:crDate>2026-01-15T10:00:00Z</domain:crDate><domain:exDate>2027-01-15T10:00:00Z</domain:exDate>`)

	got = roundTrip(t, c, domCreate("EXAMPLE.Com", "C-2"))
	assert.Contains(t, got, `code="2302"`)
	assert.Contains(t, got, `<epp:undef>example.com</epp:undef>`)

	got = roundTrip(t, c, objCmd("domain", "create", `<domain:name>b.example</domain:name><domain:period unit="m">12</domain:period><domain:registrant>regc1</domain:registrant>`, "C-3"))
	assert.Contains(t, got, `<domain:exDate>2027-01-15T10:00:00Z</domain:exDate>`)

	got = roundTrip(t, c, objCmd("domain", "create", `<domain:name>c.example</domain:name><domain:period unit="y">0</domain:period><domain:registrant>regc1</domain:registrant>`, "C-4"))
	assert.Contains(t, got, `code="2306"`)

	got = roundTrip(t, c, objCmd("domain", "create", ``, "C-5"))
	assert.Contains(t, got, `code="2003"`)
}

func TestDomainCheckStateful(t *testing.T) {
	c := connAs(t, statefulAddr(t, fixedCfg(t)), "reg-a")
	ensureRegistrant(t, c)
	require.Contains(t, roundTrip(t, c, domCreate("example.com", "C-1")), `code="1000"`)

	got := roundTrip(t, c, domCheck("example.com", "K-1"))
	assert.Contains(t, got, `<domain:name avail="0">example.com</domain:name><domain:reason>In use</domain:reason>`)
	got = roundTrip(t, c, domCheck("EXAMPLE.COM", "K-2"))
	assert.Contains(t, got, `<domain:name avail="0">EXAMPLE.COM</domain:name>`)
	got = roundTrip(t, c, domCheck("free.example", "K-3"))
	assert.Contains(t, got, `<domain:name avail="1">free.example</domain:name>`)

	got = roundTrip(t, c, domCheck("a&amp;b.example", "K-4"))
	assert.Contains(t, got, `<domain:name avail="0">a&amp;b.example</domain:name>`)
	assert.Contains(t, got, `<domain:reason>invalid name</domain:reason>`)
	var v struct{}
	require.NoError(t, xml.Unmarshal([]byte(got), &v))
}

func TestDomainNameNormalisation(t *testing.T) {
	c := connAs(t, statefulAddr(t, fixedCfg(t)), "reg-a")
	ensureRegistrant(t, c)

	got := roundTrip(t, c, domCreate("münchen.example", "N-1"))
	assert.Contains(t, got, `<domain:name>xn--mnchen-3ya.example</domain:name>`)
	got = roundTrip(t, c, domCheck("XN--MNCHEN-3YA.EXAMPLE", "N-2"))
	assert.Contains(t, got, `avail="0"`)
	assert.Contains(t, roundTrip(t, c, domCreate("a_b.example", "N-3")), `code="2005"`)
	assert.Contains(t, roundTrip(t, c, domCreate("a..example", "N-4")), `code="2005"`)
}

func TestStateScopes(t *testing.T) {
	t.Run("global", func(t *testing.T) {
		addr := statefulAddr(t, fixedCfg(t))
		a, b := connAs(t, addr, "reg-a"), connAs(t, addr, "reg-b")
		ensureRegistrant(t, a)
		require.Contains(t, roundTrip(t, a, domCreate("shared.example", "G-1")), `code="1000"`)
		assert.Contains(t, roundTrip(t, b, domCreate("shared.example", "G-2")), `code="2302"`)
	})
	t.Run("registrar", func(t *testing.T) {
		cfg := fixedCfg(t)
		cfg.StateScope = ScopeRegistrar
		addr := statefulAddr(t, cfg)
		a, b := connAs(t, addr, "reg-a"), connAs(t, addr, "reg-b")
		ensureRegistrant(t, a)
		ensureRegistrant(t, b)
		require.Contains(t, roundTrip(t, a, domCreate("shared.example", "R-1")), `code="1000"`)
		assert.Contains(t, roundTrip(t, b, domCheck("shared.example", "R-2")), `avail="1"`)
		assert.Contains(t, roundTrip(t, b, domCreate("shared.example", "R-3")), `code="1000"`)
		a2 := connAs(t, addr, "reg-a")
		assert.Contains(t, roundTrip(t, a2, domCheck("shared.example", "R-4")), `avail="0"`)
	})
	t.Run("connection", func(t *testing.T) {
		cfg := fixedCfg(t)
		cfg.StateScope = ScopeConnection
		addr := statefulAddr(t, cfg)
		a := connAs(t, addr, "reg-a")
		ensureRegistrant(t, a)
		require.Contains(t, roundTrip(t, a, domCreate("shared.example", "C-1")), `code="1000"`)
		a2 := connAs(t, addr, "reg-a")
		assert.Contains(t, roundTrip(t, a2, domCheck("shared.example", "C-2")), `avail="1"`)
	})
}

func transcript(t *testing.T) string {
	t.Helper()
	addr := statefulAddr(t, fixedCfg(t))
	c, err := net.Dial("tcp", addr)
	require.NoError(t, err)
	t.Cleanup(func() { _ = c.Close() }) //nolint:errcheck // test teardown
	require.NoError(t, c.SetReadDeadline(time.Now().Add(2*time.Second)))
	g, err := frame.ReadFrame(c)
	require.NoError(t, err)
	var sb strings.Builder
	sb.Write(g)
	for _, f := range []string{
		loginAs("reg-a", "pw", "D-0"),
		validContact(testRegistrant, "D-0b"),
		domCreate("one.example", "D-1"),
		domCreate("two.example", "D-2"),
		domCreate("ONE.example", "D-3"),
		domCheck("one.example", "D-4"),
		domCreate("bad_name.example", "D-5"),
	} {
		sb.WriteString(roundTrip(t, c, f))
	}
	return sb.String()
}

func TestDeterministicTranscript(t *testing.T) {
	a, b := transcript(t), transcript(t)
	assert.Equal(t, a, b)
	assert.Contains(t, a, `<svDate>`+wiringStart+`</svDate>`)
}

func TestClockAdvanceAffectsDates(t *testing.T) {
	s := New(fixedCfg(t))
	s.Clock().Advance(48 * time.Hour)
	c := connAs(t, startServer(t, s), "reg-a")
	ensureRegistrant(t, c)
	got := roundTrip(t, c, domCreate("late.example", "A-1"))
	assert.Contains(t, got, `<domain:crDate>2026-01-17T10:00:00Z</domain:crDate>`)
}

func TestStatefulMismatchUsesClock(t *testing.T) {
	addr := faultAddr(t, fixedCfg(t), fault.FaultProfile{FaultMismatch: "domain:create"})
	c := loggedInConn(t, addr)
	got := roundTrip(t, c, objCmd("domain", "create", objBody("domain", "create"), "M-1"))
	assert.Contains(t, got, "mismatch-sentinel.example")
	assert.Contains(t, got, `<domain:crDate>2026-01-15T10:00:00Z</domain:crDate>`)
	assert.Contains(t, got, `<domain:exDate>2027-01-15T10:00:00Z</domain:exDate>`)

	addr = faultAddr(t, fixedCfg(t), fault.FaultProfile{FaultMismatch: "contact:create"})
	c = loggedInConn(t, addr)
	got = roundTrip(t, c, objCmd("contact", "create", objBody("contact", "create"), "M-2"))
	assert.Contains(t, got, `<contact:crDate>2026-01-15T10:00:00Z</contact:crDate>`)
}

func TestMaxObjectsStateful(t *testing.T) {
	cfg := fixedCfg(t)
	cfg.Limits.MaxObjects = 2
	c := connAs(t, statefulAddr(t, cfg), "reg-a")
	ensureRegistrant(t, c)
	require.Contains(t, roundTrip(t, c, domCreate("one.example", "X-1")), `code="1000"`)
	got := roundTrip(t, c, domCreate("two.example", "X-2"))
	assert.Contains(t, got, `code="2400"`)
	assert.Contains(t, got, `<reason>registry object limit reached (max-objects)</reason>`)

	cfg.StateScope = ScopeRegistrar
	addr := statefulAddr(t, cfg)
	a, b := connAs(t, addr, "reg-a"), connAs(t, addr, "reg-b")
	ensureRegistrant(t, a)
	ensureRegistrant(t, b)
	require.Contains(t, roundTrip(t, a, domCreate("one.example", "X-3")), `code="1000"`)
	assert.Contains(t, roundTrip(t, a, domCreate("two.example", "X-4")), `code="2400"`)
	assert.Contains(t, roundTrip(t, b, domCreate("one.example", "X-5")), `code="1000"`)
}

func TestParseStateScope(t *testing.T) {
	for _, s := range []StateScope{ScopeGlobal, ScopeRegistrar, ScopeConnection} {
		got, err := ParseStateScope(string(s))
		require.NoError(t, err)
		assert.Equal(t, s, got)
	}
	for _, s := range []string{"", "bogus"} {
		_, err := ParseStateScope(s)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "must be global, registrar or connection")
	}
}
