//go:build unit

package eppsim

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/pkg/epp/record"
	"github.com/riftcell/epp-test/pkg/fault"
)

const replayRecStart = "2025-03-01T00:00:00Z"

func replayResp(code, msg, resData string) string {
	return `<?xml version="1.0" encoding="UTF-8"?><epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><response><result code="` + code +
		`"><msg>` + msg + `</msg></result>` + resData + `<trID><clTRID>REC-CL</clTRID><svTRID>REC-SV</svTRID></trID></response></epp>`
}

func replayDomInfoData(name string) string {
	return `<resData><domain:infData xmlns:domain="urn:ietf:params:xml:ns:domain-1.0"><domain:name>` + name +
		`</domain:name><domain:roid>R1-TEST</domain:roid><domain:crDate>2025-03-01T10:00:00.0Z</domain:crDate></domain:infData></resData>`
}

func replayRec(ex ...record.Exchange) *record.Recording {
	for i := range ex {
		ex[i].Seq = i + 1
		if ex[i].Request == "" {
			ex[i].Request = "<epp/>"
		}
	}
	return &record.Recording{
		Header:    record.Header{Version: 1, Started: replayRecStart, Source: record.SourceImport, Tool: "test", Redacted: true},
		Exchanges: ex,
	}
}

func replayDomEx(id, code, data string) record.Exchange {
	return record.Exchange{Command: "domain:info", ID: id, Response: replayResp(code, "rec", data)}
}

func replayCfg(rec *record.Recording) Config {
	return Config{
		Replay: rec, ReplaySource: "test",
		ClockStart: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
	}
}

func TestReplayStateful(t *testing.T) {
	rec := replayRec(replayDomEx("a.example", "1000", replayDomInfoData("a.example")))
	s := New(replayCfg(rec))
	c := loggedInConn(t, startServer(t, s))
	got := roundTrip(t, c, domInfo("a.example", "", "", "RP-1"))
	assert.Contains(t, got, "<domain:crDate>2026-01-01T10:00:00.0Z</domain:crDate>")
	assert.Contains(t, got, "<clTRID>RP-1</clTRID>")
	assert.Regexp(t, `<svTRID>mock-\d+</svTRID>`, got)
	assert.Contains(t, s.ReplaySummary(), "replay=test")
}

func TestReplayStateless(t *testing.T) {
	rec := replayRec(replayDomEx("a.example", "1000", replayDomInfoData("a.example")))
	cfg := replayCfg(rec)
	cfg.Mode = ModeStateless
	c := dialServer(t, startServer(t, New(cfg)))
	got := roundTrip(t, c, domInfo("a.example", "", "", "RP-1"))
	assert.Contains(t, got, "<domain:crDate>2026-01-01T10:00:00.0Z</domain:crDate>")
	assert.Contains(t, got, "<clTRID>RP-1</clTRID>")
	assert.Regexp(t, `<svTRID>mock-\d+</svTRID>`, got)
}

func TestReplayOrderedWithinKey(t *testing.T) {
	rec := replayRec(
		replayDomEx("a.example", "1000", replayDomInfoData("a.example")),
		replayDomEx("a.example", "2303", ""),
	)
	c := loggedInConn(t, startServer(t, New(replayCfg(rec))))
	assert.Contains(t, roundTrip(t, c, domInfo("a.example", "", "", "O-1")), `code="1000"`)
	assert.Contains(t, roundTrip(t, c, domInfo("a.example", "", "", "O-2")), `code="2303"`)
	// Exhausted: falls through to the core, which has no such domain.
	got := roundTrip(t, c, domInfo("a.example", "", "", "O-3"))
	assert.Contains(t, got, `code="2303"`)
	assert.Contains(t, got, "<svTRID>mock-")
	assert.NotContains(t, got, "rec</msg>")
}

func TestReplayCommandOnlyKey(t *testing.T) {
	rec := replayRec(
		record.Exchange{Command: "contact:info", IDRedacted: true, Response: replayResp("1000", "first", "")},
		record.Exchange{Command: "contact:info", IDRedacted: true, Response: replayResp("1000", "second", "")},
	)
	c := loggedInConn(t, startServer(t, New(replayCfg(rec))))
	assert.Contains(t, roundTrip(t, c, contactInfo("anything-1", "", "C-1")), "<msg>first</msg>")
	assert.Contains(t, roundTrip(t, c, contactInfo("other-2", "", "C-2")), "<msg>second</msg>")
}

func strictRec() *record.Recording {
	return replayRec(replayDomEx("a.example", "1000", replayDomInfoData("a.example")))
}

func TestReplayStrict(t *testing.T) {
	for _, mode := range []Mode{ModeStateful, ModeStateless} {
		cfg := replayCfg(strictRec())
		cfg.Mode, cfg.ReplayStrict = mode, true
		addr := startServer(t, New(cfg))
		var c = dialServer(t, addr)
		if mode == ModeStateful {
			c = loggedInConn(t, addr)
		}
		miss := roundTrip(t, c, domInfo("b.example", "", "", "ST-1"))
		assert.Contains(t, miss, `code="2400"`)
		assert.Contains(t, miss, "domain:info b.example")
		assert.Contains(t, miss, "<clTRID>ST-1</clTRID>")
		// Session stays open and a recorded command still answers.
		assert.Contains(t, roundTrip(t, c, domInfo("a.example", "", "", "ST-2")), `code="1000"`)
		// Exhausted key.
		assert.Contains(t, roundTrip(t, c, domInfo("a.example", "", "", "ST-3")), `code="2400"`)
		poll := roundTrip(t, c, pollFrame("req", "", "ST-4"))
		assert.Contains(t, poll, `code="2400"`)
		assert.Contains(t, poll, "for poll")
	}
}

func TestReplayStrictKeepsEarlierGates(t *testing.T) {
	cfg := replayCfg(strictRec())
	cfg.ReplayStrict = true
	cfg.Limits = Limits{MaxCheckNames: 1}
	addr := startServer(t, New(cfg))
	pre := dialServer(t, addr)
	assert.Contains(t, roundTrip(t, pre, domInfo("a.example", "", "", "G-1")), `code="2002"`)
	c := loggedInConn(t, addr)
	got := roundTrip(t, c, objCmd("domain", "check", "<domain:name>a.example</domain:name><domain:name>b.example</domain:name>", "G-2"))
	assert.Contains(t, got, `code="2306"`)
}

func TestReplayPrecedence(t *testing.T) {
	t.Run("fault", func(t *testing.T) {
		cfg := replayCfg(strictRec())
		cfg.Profile = fault.FaultProfile{FaultMismatch: "domain:info"}
		c := loggedInConn(t, startServer(t, New(cfg)))
		got := roundTrip(t, c, domInfo("a.example", "", "", "F-1"))
		assert.NotContains(t, got, "R1-TEST")
		assert.NotContains(t, got, "<domain:crDate>2026-01-01T10:00:00.0Z")
	})
	t.Run("fixtures", func(t *testing.T) {
		cfg := replayCfg(replayRec(
			replayDomEx("a.example", "1000", replayDomInfoData("a.example")),
			replayDomEx("c.example", "1000", replayDomInfoData("c.example")),
		))
		cfg.Fixtures = fixtureSet(t, `version: 1
fixtures:
  - name: user
    match: {command: "domain:info", id: "a.example"}
    respond: {code: 2201}
`)
		c := loggedInConn(t, startServer(t, New(cfg)))
		assert.Contains(t, roundTrip(t, c, domInfo("a.example", "", "", "U-1")), `code="2201"`)
		assert.Contains(t, roundTrip(t, c, domInfo("c.example", "", "", "U-2")), "R1-TEST")
	})
	t.Run("profile", func(t *testing.T) {
		cfg := inxCfg(t)
		cfg.Replay, cfg.ReplaySource = replayRec(record.Exchange{
			Command: "domain:check", ID: "example.com",
			Response: replayResp("1000", "replayed-check", ""),
		}), "test"
		cfg.ClockStart = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		c := connAs(t, statefulAddr(t, cfg), "reg-a")
		body, ext := inxFeeCheck("example.com")
		got := roundTrip(t, c, objCmdExt("domain", "check", body, ext, "P-1"))
		assert.Contains(t, got, "replayed-check")
		assert.NotContains(t, got, "<fee:fee>")
	})
	t.Run("miss", func(t *testing.T) {
		c := loggedInConn(t, startServer(t, New(replayCfg(strictRec()))))
		got := roundTrip(t, c, domCheck("zzz.example", "M-1"))
		assert.Contains(t, got, `code="1000"`)
		assert.Contains(t, got, "zzz.example")
	})
}

func TestReplayReset(t *testing.T) {
	rec := replayRec(
		replayDomEx("a.example", "1000", replayDomInfoData("a.example")),
		replayDomEx("a.example", "2303", ""),
	)
	s := New(replayCfg(rec))
	addr := startServer(t, s)
	c := loggedInConn(t, addr)
	assert.Contains(t, roundTrip(t, c, domInfo("a.example", "", "", "R-1")), `code="1000"`)
	require.NoError(t, s.Reset())
	c = loggedInConn(t, addr)
	assert.Contains(t, roundTrip(t, c, domInfo("a.example", "", "", "R-2")), `code="1000"`)
}

func TestReplayNewServerErrors(t *testing.T) {
	_, err := NewServer(replayCfg(replayRec(record.Exchange{Command: "hello", Response: replayResp("1000", "x", "")})))
	require.Error(t, err)

	cfg := Config{ReplayStrict: true}
	s, err := NewServer(cfg)
	require.NoError(t, err)
	assert.Empty(t, s.ReplaySummary())
	assert.False(t, s.replayStrict)
	assert.False(t, strings.Contains(s.ReplaySummary(), "replay="))
}
