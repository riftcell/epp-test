//go:build unit

package seed

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	"github.com/riftcell/epp-test/internal/eppsim/simtime"
	"github.com/riftcell/epp-test/internal/eppsim/store"
)

func quarOpts() store.Options {
	return store.Options{Clock: simtime.New(start), Seed: 1, Quarantine: 960 * time.Hour, ScheduledDelete: true}
}

const quarHead = `
contacts:
  - {id: ctc1, clID: reg-a, crDate: 2025-06-01T00:00:00Z, email: a@example.com, postalInfo: [{type: int, name: N, addr: {city: B, cc: DE}}]}
domains:
`

const quarSeed = quarHead + `
  - {name: sched.example, clID: reg-a, registrant: ctc1, crDate: 2025-06-01T00:00:00Z, exDate: 2026-06-01T00:00:00Z, scheduledDelete: 2026-03-01T00:00:00Z}
  - name: quar.example
    clID: reg-a
    registrant: ctc1
    crDate: 2025-06-01T00:00:00Z
    exDate: 2026-06-01T00:00:00Z
    statuses: [pendingDelete]
    deleteAt: 2026-01-10T00:00:00Z
    quarantine: {start: 2026-01-10T00:00:00Z, end: 2026-02-19T00:00:00Z}
`

func TestQuarantineSeedRoundTrip(t *testing.T) {
	s, err := Parse("x.yaml", []byte(quarSeed))
	require.NoError(t, err)
	snap, err := s.Check(start, quarOpts())
	require.NoError(t, err)
	r1 := store.New(quarOpts())
	require.NoError(t, r1.Load(snap))
	snap1 := r1.Snapshot()
	require.Len(t, snap1.Domains, 2)
	var q, sc store.SnapDomain
	for _, d := range snap1.Domains {
		if d.Name == "quar.example" {
			q = d
		} else {
			sc = d
		}
	}
	require.NotNil(t, q.Quarantine)
	assert.Equal(t, time.Date(2026, 2, 19, 0, 0, 0, 0, time.UTC), q.Quarantine.End)
	assert.Equal(t, time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC), sc.ScheduledDelete)

	data, err := yaml.Marshal(FromSnapshot(snap1, false))
	require.NoError(t, err)
	assert.Contains(t, string(data), "scheduledDelete:")
	assert.Contains(t, string(data), "quarantine:")
	back, err := Parse("e.yaml", data)
	require.NoError(t, err)
	snap2, err := back.Build(start)
	require.NoError(t, err)
	r2 := store.New(quarOpts())
	require.NoError(t, r2.Load(snap2))
	assert.Equal(t, snap1.Domains, r2.Snapshot().Domains)
}

func TestQuarantineSeedUnusedIsOmitted(t *testing.T) {
	s, err := Parse("x.yaml", []byte(quarHead+"  - {name: a.example, clID: reg-a, registrant: ctc1, crDate: 2025-06-01T00:00:00Z, exDate: 2026-06-01T00:00:00Z}\n"))
	require.NoError(t, err)
	snap, err := s.Check(start, quarOpts())
	require.NoError(t, err)
	data, err := yaml.Marshal(FromSnapshot(snap, false))
	require.NoError(t, err)
	assert.NotContains(t, string(data), "scheduledDelete")
	assert.NotContains(t, string(data), "quarantine")
}

func TestQuarantineSeedChecks(t *testing.T) {
	base := "  - {name: x.example, clID: reg-a, registrant: ctc1, crDate: 2025-06-01T00:00:00Z, exDate: 2026-06-01T00:00:00Z, "
	cases := map[string]struct {
		line, want string
		opts       func() store.Options
	}{
		"no pendingDelete": {base + "quarantine: {}}\n", "requires status pendingDelete", quarOpts},
		"with rgp": {base + "statuses: [pendingDelete], deleteAt: 2026-01-10T00:00:00Z, quarantine: {}, rgp: {status: redemptionPeriod}}\n", "excludes rgp", func() store.Options {
			o := quarOpts()
			o.RGP = true
			return o
		}},
		"scheduled with pendingDelete": {base + "statuses: [pendingDelete], deleteAt: 2026-01-10T00:00:00Z, scheduledDelete: 2026-03-01T00:00:00Z}\n", "excludes status pendingDelete", quarOpts},
		"quarantine off": {base + "statuses: [pendingDelete], deleteAt: 2026-01-10T00:00:00Z, quarantine: {}}\n", "requires quarantine mode", func() store.Options {
			o := quarOpts()
			o.Quarantine = 0
			return o
		}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			s, err := Parse("x.yaml", []byte(quarHead+c.line))
			require.NoError(t, err)
			_, err = s.Check(start, c.opts())
			require.Error(t, err)
			assert.Contains(t, err.Error(), c.want)
		})
	}
}
