//go:build unit

package seed

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	"github.com/riftcell/epp-test/internal/eppsim/store"
)

const lockHead = `
contacts:
  - id: ctc1
    clID: reg-a
    email: a@example.com
    postalInfo:
      - {type: int, name: N, addr: {city: Berlin, cc: DE}}
domains:
  - name: a.example
    clID: reg-a
    registrant: ctc1
`

func loadLock(t *testing.T, domainTail string) (*store.Registry, error) {
	t.Helper()
	s, err := Parse("x.yaml", []byte(lockHead+domainTail))
	require.NoError(t, err)
	snap, err := s.Check(start, lifeOpts())
	if err != nil {
		return nil, err
	}
	r := store.New(lifeOpts())
	require.NoError(t, r.Load(snap))
	return r, nil
}

const lockAll = `    statuses: [serverDeleteProhibited, serverTransferProhibited, serverUpdateProhibited]
    registryLock: true
`

func TestSeedRegistryLockLoadsAndUnlocks(t *testing.T) {
	r, err := loadLock(t, lockAll)
	require.NoError(t, err)
	require.NoError(t, r.UnlockDomain("a.example"))
	assert.Empty(t, r.Snapshot().Domains[0].Statuses)
}

func TestSeedMarkerValidation(t *testing.T) {
	_, err := loadLock(t, "    statuses: [serverDeleteProhibited]\n    registryLock: true\n")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "registryLock requires serverDeleteProhibited, serverTransferProhibited and serverUpdateProhibited")
	_, err = loadLock(t, "    suspended: true\n")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "suspended requires serverHold")
}

func roundTrip(t *testing.T, r *store.Registry) (string, *store.Registry) {
	t.Helper()
	snap1 := r.Snapshot()
	data, err := yaml.Marshal(FromSnapshot(snap1, false))
	require.NoError(t, err)
	back, err := Parse("e.yaml", data)
	require.NoError(t, err)
	snap2, err := back.Build(start)
	require.NoError(t, err)
	r2 := store.New(lifeOpts())
	require.NoError(t, r2.Load(snap2))
	assert.Equal(t, snap1, r2.Snapshot())
	return string(data), r2
}

func TestSeedMarkerExport(t *testing.T) {
	r, err := loadLock(t, lockAll)
	require.NoError(t, err)
	data, _ := roundTrip(t, r)
	assert.Contains(t, data, "registryLock: true")
	assert.NotContains(t, data, "registryLockOwned")

	// subset ownership: update-prohibited pre-existed
	r = store.New(lifeOpts())
	s, err := Parse("x.yaml", []byte(lockHead))
	require.NoError(t, err)
	snap, err := s.Build(start)
	require.NoError(t, err)
	require.NoError(t, r.Load(snap))
	require.NoError(t, r.SetServerStatus("a.example", "serverUpdateProhibited"))
	require.NoError(t, r.LockDomain("a.example"))
	data, r2 := roundTrip(t, r)
	assert.Contains(t, data, "registryLockOwned")
	require.NoError(t, r2.UnlockDomain("a.example"))
	assert.Equal(t, []string{"serverUpdateProhibited"}, r2.Snapshot().Domains[0].Statuses)

	// hold preset
	require.NoError(t, r.UnlockDomain("a.example"))
	require.NoError(t, r.SetServerStatus("a.example", "serverHold"))
	require.NoError(t, r.SuspendDomain("a.example"))
	data, _ = roundTrip(t, r)
	assert.Contains(t, data, "holdPreset: true")

	// unmarked domains emit no new keys
	plain, err := Parse("x.yaml", []byte(lockHead))
	require.NoError(t, err)
	ps, err := plain.Build(start)
	require.NoError(t, err)
	pr := store.New(lifeOpts())
	require.NoError(t, pr.Load(ps))
	out, err := yaml.Marshal(FromSnapshot(pr.Snapshot(), false))
	require.NoError(t, err)
	for _, k := range []string{"registryLock", "suspended", "holdPreset"} {
		assert.False(t, strings.Contains(string(out), k), k)
	}
}
