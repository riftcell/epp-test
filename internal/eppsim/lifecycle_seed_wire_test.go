//go:build unit

package eppsim

import (
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const staleSeedYAML = `
contacts:
  - id: regc1
    clID: reg-a
    postalInfo:
      - type: int
        name: Test
        addr: {city: Berlin, cc: DE}
    email: a@example.com
domains:
  - name: stale.example
    clID: reg-a
    registrant: regc1
    crDate: 2022-06-01T00:00:00Z
    exDate: 2023-06-01T00:00:00Z
`

var qDateRe = regexp.MustCompile(`<qDate>([^<]+)</qDate>`)

// A seeded domain several exDates in the past is untouched at load and replayed (one renewal and one poll message per
// missed exDate, event times true) by the first command (Phase 21 D-18, D-19).
func TestSeededPastExDateReplaysOnFirstCommandWire(t *testing.T) {
	cfg := fixedCfg(t) // virtual clock 2026-01-15T10:00:00Z
	cfg.RGP, cfg.Grace = true, true
	cfg.ExDateMode = "autorenew"
	cfg.PollEvents = "autorenew"
	cfg.Seed = mustSeed(t, staleSeedYAML)
	s := New(cfg)
	addr := startServer(t, s)

	st, err := s.State("")
	require.NoError(t, err)
	require.Len(t, st.Domains, 1)
	assert.Equal(t, "2023-06-01T00:00:00Z", string(st.Domains[0].ExDate), "load must not apply the missed renewals")

	a := connAs(t, addr, "reg-a")
	info := roundTrip(t, a, domInfo("stale.example", "", "", "I-1"))
	assert.Contains(t, info, `<domain:exDate>2026-06-01T00:00:00Z</domain:exDate>`)

	var qdates []string
	for i := 0; i < 3; i++ {
		got := roundTrip(t, a, pollFrame("req", "", "P-1"))
		m := qDateRe.FindStringSubmatch(got)
		require.NotNil(t, m, got)
		qdates = append(qdates, m[1])
		id := regexp.MustCompile(`<msgQ count="\d+" id="(\d+)"`).FindStringSubmatch(got)
		require.NotNil(t, id, got)
		require.Contains(t, roundTrip(t, a, pollFrame("ack", id[1], "P-2")), `code="1000"`)
	}
	assert.Equal(t, []string{"2023-06-01T00:00:00Z", "2024-06-01T00:00:00Z", "2025-06-01T00:00:00Z"}, qdates)
	assert.Contains(t, roundTrip(t, a, pollFrame("req", "", "P-3")), `code="1300"`)
}
