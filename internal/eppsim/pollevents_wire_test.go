//go:build unit

package eppsim

import (
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func evCfg(events, exMode string) func(*Config) {
	return func(c *Config) {
		c.Grace = true
		c.ExDateMode = exMode
		c.PollEvents = events
	}
}

func TestPollEventExpiryWire(t *testing.T) {
	s, c := rgpEnv(t, evCfg("expiry", "expire"))
	_, err := s.AdvanceBy("+367d")
	require.NoError(t, err)
	got := roundTrip(t, c, eppCmd(`<poll op="req"/>`, "P1"))
	assert.Contains(t, got, `code="1301"`)
	assert.Contains(t, got, `<msg>Domain example.com expired.</msg>`)
	assert.Contains(t, got, `<qDate>2027-01-15T10:00:00Z</qDate>`)
	assert.NotContains(t, got, "panData")
	assert.Contains(t, roundTrip(t, c, eppCmd(`<poll op="ack" msgID="1"/>`, "P2")), `code="1000"`)
	assert.Contains(t, roundTrip(t, c, eppCmd(`<poll op="req"/>`, "P3")), `code="1300"`)
}

func TestPollEventPurgeWire(t *testing.T) {
	s, c := rgpEnv(t, evCfg("purge,restore", ""))
	s.Clock().Advance(6 * day) // add grace lapsed, so the delete enters RGP
	deleteIt(t, c)
	s.Clock().Advance(40 * day)
	got := roundTrip(t, c, eppCmd(`<poll op="req"/>`, "P1"))
	assert.Contains(t, got, `code="1301"`)
	assert.Contains(t, got, `<domain:name paResult="1">example.com</domain:name>`)
	assert.Contains(t, got, `<domain:paTRID><svTRID>MOCK-EVT-1</svTRID></domain:paTRID>`)
	// 30d redemption + 5d pendingDelete after the delete at 2026-01-21T10:00:00Z
	assert.Contains(t, got, `<domain:paDate>2026-02-25T10:00:00Z</domain:paDate>`)
}

func TestPollEventRestoreWire(t *testing.T) {
	s, c := rgpEnv(t, evCfg("restore", ""))
	s.Clock().Advance(6 * day) // add grace lapsed, so the delete enters RGP
	deleteIt(t, c)
	require.Contains(t, roundTrip(t, c, reqRestore("example.com", "RQ")), `code="1000"`)
	require.Contains(t, roundTrip(t, c, repRestore("example.com", fullReport(), "RP")), `code="1000"`)
	got := roundTrip(t, c, eppCmd(`<poll op="req"/>`, "P1"))
	assert.Contains(t, got, `paResult="1"`)
	assert.Contains(t, roundTrip(t, c, eppCmd(`<poll op="ack" msgID="1"/>`, "P2")), `code="1000"`)

	// second delete, restore request that lapses
	require.Contains(t, roundTrip(t, c, domDelete("example.com", "D2")), `code="1001"`)
	require.Contains(t, roundTrip(t, c, reqRestore("example.com", "RQ2")), `code="1000"`)
	s.Clock().Advance(10 * day)
	got = roundTrip(t, c, eppCmd(`<poll op="req"/>`, "P3"))
	assert.Contains(t, got, `paResult="0"`)
	assert.Regexp(t, regexp.MustCompile(`<domain:paDate>\d{4}-\d{2}-\d{2}T[0-9:]+Z</domain:paDate>`), got)
}

func TestPollEventStatusWire(t *testing.T) {
	s, c := rgpEnv(t, evCfg("status", ""))
	require.Contains(t, roundTrip(t, c, domUpdate("example.com", `<domain:add><domain:status s="clientHold"/></domain:add>`, "U1")), `code="1000"`)
	assert.Contains(t, roundTrip(t, c, eppCmd(`<poll op="req"/>`, "P0")), `code="1300"`)
	require.NoError(t, s.SetServerStatus("reg-a", "example.com", "serverHold"))
	got := roundTrip(t, c, eppCmd(`<poll op="req"/>`, "P1"))
	assert.Contains(t, got, `<msg>Status serverHold added.</msg>`)
	assert.NotContains(t, got, "panData")
}

func TestPollEventQueueCapWire(t *testing.T) {
	s, c := rgpEnv(t, func(cfg *Config) {
		evCfg("autorenew", "autorenew")(cfg)
		cfg.Limits = DefaultLimits()
		cfg.Limits.MaxQueue = 1
	})
	_, err := s.AdvanceBy("+1200d")
	require.NoError(t, err)
	got := roundTrip(t, c, eppCmd(`<poll op="req"/>`, "P1"))
	assert.Contains(t, got, `<msgQ count="1" id="1">`)
	assert.Contains(t, got, `auto-renewed until 2028-01-15.`)
	info := roundTrip(t, c, domInfo("example.com", "", "", "I1"))
	assert.Contains(t, info, `<domain:exDate>2030-01-15`)
}

func TestPollEventsEmptyPin(t *testing.T) {
	s, c := rgpEnv(t, evCfg("", "expire"))
	s.Clock().Advance(6 * day) // add grace lapsed, so the delete enters RGP
	deleteIt(t, c)
	require.NoError(t, s.SetServerStatus("reg-a", "example.com", "serverHold"))
	s.Clock().Advance(400 * day)
	got := roundTrip(t, c, eppCmd(`<poll op="req"/>`, "P1"))
	assert.Contains(t, got, `code="1300"`)
	assert.NotContains(t, got, "<msgQ")
}
