//go:build unit

package eppsim

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const p33NicatSeed = `
contacts:
  - {id: ctc1, clID: reg-a, crDate: 2025-06-01T00:00:00Z, email: a@example.com, postalInfo: [{type: int, name: N, addr: {city: B, cc: AT}}]}
domains:
  - {name: wd.example.at, clID: nic.at, registrant: ctc1, crDate: 2025-06-01T00:00:00Z, exDate: 2027-06-01T00:00:00Z, withdrawn: true, zd: true}
  - name: attr.example.at
    clID: reg-a
    registrant: ctc1
    crDate: 2025-06-01T00:00:00Z
    exDate: 2027-06-01T00:00:00Z
    nsAttr:
      - {name: ns1.attr.example.at, addrs: ["192.0.2.1"]}
      - {name: ns2.other.net}
  - {name: sched.example.at, clID: reg-a, registrant: ctc1, crDate: 2025-06-01T00:00:00Z, exDate: 2027-06-01T00:00:00Z, scheduledDelete: 2027-06-01T00:00:00Z}
`

func TestStateExportsPhase33Fields(t *testing.T) {
	cfg := profCfg(t, "nicat")
	cfg.HostAttr = true
	cfg.Seed = mustSeed(t, p33NicatSeed)
	s, err := NewServer(cfg)
	require.NoError(t, err)
	st, err := s.State("")
	require.NoError(t, err)
	raw, err := json.Marshal(st)
	require.NoError(t, err)
	for _, k := range []string{`"withdrawn":true`, `"zd":true`, `"nsAttr"`, `"scheduledDelete"`} {
		assert.Contains(t, string(raw), k)
	}
	// nothing leaks into a registry that uses none of the features
	plain, err := NewServer(profCfg(t, "nicat"))
	require.NoError(t, err)
	st, err = plain.State("")
	require.NoError(t, err)
	raw, err = json.Marshal(st)
	require.NoError(t, err)
	for _, k := range []string{"withdrawn", `"zd"`, "nsAttr", "nackReason"} {
		assert.NotContains(t, string(raw), k)
	}
}

func TestStateWithdrawnSeedOldSponsor2201(t *testing.T) {
	cfg := profCfg(t, "nicat")
	cfg.Seed = mustSeed(t, p33NicatSeed)
	cfg.HostAttr = true
	addr := statefulAddr(t, cfg)
	a := connAs(t, addr, "reg-a")
	assert.Contains(t, roundTrip(t, a, domInfo("wd.example.at", "", "", "I-1")), `code="2201"`)
}

func TestSeedNsAttrNeedsHostAttr(t *testing.T) {
	cfg := profCfg(t, "nicat")
	cfg.Seed = mustSeed(t, p33NicatSeed)
	cfg.HostAttr = false
	_, err := NewServer(cfg)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "host attr")
}
