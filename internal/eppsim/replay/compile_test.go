//go:build unit

package replay

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/internal/eppsim/fixture"
	"github.com/riftcell/epp-test/pkg/epp/record"
)

const ns = `xmlns="urn:ietf:params:xml:ns:epp-1.0"`

func resp(msg string) string {
	return `<epp ` + ns + `><response><result code="1000"><msg>` + msg + `</msg></result>` +
		`<trID><clTRID>old-cl</clTRID><svTRID>old-sv</svTRID></trID></response></epp>`
}

func rec(ex ...record.Exchange) *record.Recording {
	for i := range ex {
		ex[i].Seq = i + 1
	}
	return &record.Recording{
		Header:    record.Header{Version: 1, Source: "import", Tool: "test", Redacted: true, Redaction: record.LevelStrict, Started: "2025-03-01T00:00:00Z"},
		Exchanges: ex,
	}
}

var clock = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

func render(t *testing.T, s *fixture.Set, cs *fixture.Counters, req fixture.Request) string {
	t.Helper()
	sel, ok := s.Select(req, cs, "")
	require.True(t, ok, "%+v", req)
	r, err := sel.Render(fixture.Env{ClTRID: "live-1", SvTRID: func() string { return "mock-9" }, Now: clock})
	require.NoError(t, err)
	return string(r.Raw)
}

func info(id string) fixture.Request {
	return fixture.Request{Command: "domain:info", Object: "domain", IDs: []string{id}}
}

func TestCompileKeyedSequences(t *testing.T) {
	res, err := Compile(rec(
		record.Exchange{Command: "domain:info", ID: "a.example", Response: resp("a1")},
		record.Exchange{Command: "domain:info", ID: "b.example", Response: resp("b1")},
		record.Exchange{Command: "domain:info", ID: "a.example", Response: resp("a2")},
	), Options{ClockStart: clock})
	require.NoError(t, err)
	assert.Equal(t, 2, res.Keys)
	assert.Equal(t, 3, res.Exchanges)
	assert.False(t, res.Set.HasEffect())
	cs := fixture.NewCounters()
	assert.Contains(t, render(t, res.Set, cs, info("b.example")), "b1")
	assert.Contains(t, render(t, res.Set, cs, info("a.example")), "a1")
	assert.Contains(t, render(t, res.Set, cs, info("a.example")), "a2")
	assert.Equal(t, "replay=r.yaml (3 exchanges, 2 keys, 0 keyed by command only, shift="+res.Shift.String()+", strict=true)", res.Summary("r.yaml", true))
}

func TestCompileCommandOnly(t *testing.T) {
	res, err := Compile(rec(
		record.Exchange{Command: "contact:info", ID: "p1", IDRedacted: true, Response: resp("c1")},
		record.Exchange{Command: "contact:info", ID: "p2", IDRedacted: true, Response: resp("c2")},
		record.Exchange{Command: "contact:info", ID: "p3", IDRedacted: true, Response: resp("c3")},
		record.Exchange{Command: "poll", Response: resp("p-req")},
		record.Exchange{Command: "poll", Response: resp("p-ack")},
		record.Exchange{Command: "domain:check", ID: "x*.example", Response: resp("chk")},
	), Options{ClockStart: clock})
	require.NoError(t, err)
	assert.Equal(t, 3, res.Keys)
	assert.Equal(t, 2, res.CommandOnly)
	cs := fixture.NewCounters()
	for _, w := range []string{"c1", "c2", "c3"} {
		assert.Contains(t, render(t, res.Set, cs, fixture.Request{Command: "contact:info", Object: "contact", IDs: []string{"real"}}), w)
	}
	assert.Contains(t, render(t, res.Set, cs, fixture.Request{Command: "poll"}), "p-req")
	assert.Contains(t, render(t, res.Set, cs, fixture.Request{Command: "poll"}), "p-ack")
	assert.Contains(t, render(t, res.Set, cs, fixture.Request{Command: "domain:check", IDs: []string{"x*.example"}}), "chk")
	_, ok := res.Set.Select(fixture.Request{Command: "domain:check", IDs: []string{"xyz.example"}}, fixture.NewCounters(), "")
	assert.False(t, ok)
}

func TestCompileSkips(t *testing.T) {
	var warns []string
	res, err := Compile(rec(
		record.Exchange{Command: "login", Response: resp("l")},
		record.Exchange{Command: "frob", Response: resp("l")},
		record.Exchange{Command: "domain:info", ID: "a", Response: `<epp ` + ns + `><greeting/></epp>`},
		record.Exchange{Command: "domain:info", ID: "a", Response: resp("ok")},
	), Options{ClockStart: clock, Warn: func(s string) { warns = append(warns, s) }})
	require.NoError(t, err)
	assert.Equal(t, 3, res.Skipped)
	assert.Contains(t, warns[0], "seq 1")

	_, err = Compile(rec(record.Exchange{Command: "login", Response: resp("l")}), Options{ClockStart: clock})
	require.EqualError(t, err, "replay: recording has no replayable exchanges")
}

func TestCompileRestampAndEscape(t *testing.T) {
	doc := `<epp ` + ns + `><response><result code="1000"><msg>{{now}} {{svTRID}}</msg></result>` +
		`<resData><d:infoData xmlns:d="urn:ietf:params:xml:ns:domain-1.0"><d:crDate>2025-03-01T10:00:00.0Z</d:crDate>` +
		`<d:exDate>2026-03-01T00:00:00Z</d:exDate></d:infoData></resData>` +
		`<trID><clTRID>old</clTRID><svTRID>oldsv</svTRID></trID></response></epp>`
	res, err := Compile(rec(record.Exchange{Command: "domain:info", ID: "a", Response: doc}), Options{ClockStart: clock})
	require.NoError(t, err)
	out := render(t, res.Set, fixture.NewCounters(), info("a"))
	assert.Contains(t, out, "{{now}} {{svTRID}}")
	assert.Contains(t, out, "<clTRID>live-1</clTRID>")
	assert.Contains(t, out, "<svTRID>mock-9</svTRID>")
	assert.Contains(t, out, ">2026-01-01T10:00:00.0Z<")
	assert.Contains(t, out, ">2027-01-01T00:00:00Z<")

	noTR := `<epp ` + ns + `><response><result code="1000"><msg>x</msg></result></response></epp>`
	res, err = Compile(rec(record.Exchange{Command: "domain:info", ID: "a", Response: noTR}), Options{ClockStart: clock})
	require.NoError(t, err)
	assert.Equal(t, noTR, render(t, res.Set, fixture.NewCounters(), info("a")))

	_, err = Compile(rec(record.Exchange{Command: "domain:info", ID: "a", Response: resp("@@EPP-REPLAY-CLTRID@@")}), Options{ClockStart: clock})
	require.Error(t, err)
}

func TestCompileShiftRange(t *testing.T) {
	r := rec(record.Exchange{Command: "poll", Response: resp("x")})
	r.Started = "1970-01-01T00:00:00Z"
	_, err := Compile(r, Options{ClockStart: time.Date(2300, 1, 1, 0, 0, 0, 0, time.UTC)})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "2300-01-01")
	assert.Contains(t, err.Error(), "1970-01-01")
}

func TestCompileNoStartWarns(t *testing.T) {
	r := rec(record.Exchange{Command: "poll", Response: resp("x")})
	r.Started = ""
	var warns []string
	res, err := Compile(r, Options{ClockStart: clock, Warn: func(s string) { warns = append(warns, s) }})
	require.NoError(t, err)
	assert.Zero(t, res.Shift)
	require.NotEmpty(t, warns)
	assert.Contains(t, warns[0], "no recording start")
}

func TestCompileManyFixturesWarns(t *testing.T) {
	var ex []record.Exchange
	for i := 0; i < 2001; i++ {
		ex = append(ex, record.Exchange{Command: "domain:info", ID: fmt.Sprintf("d%d.example", i), Response: resp("x")})
	}
	var warns []string
	_, err := Compile(rec(ex...), Options{ClockStart: clock, Warn: func(s string) { warns = append(warns, s) }})
	require.NoError(t, err)
	require.Len(t, warns, 1)
	assert.Contains(t, warns[0], "2001 fixtures")
}
