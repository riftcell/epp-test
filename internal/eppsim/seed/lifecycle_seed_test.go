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

func lifeOpts() store.Options {
	return store.Options{
		Clock: simtime.New(start), Seed: 1, RGP: true, Grace: true, ContactTransfer: true,
		TransferWindow: 5 * 24 * time.Hour,
	}
}

const lifeSeed = `
contacts:
  - id: ctc1
    clID: reg-a
    authInfo: pw-ctc1
    crDate: 2025-06-01T00:00:00Z
    email: a@example.com
    postalInfo:
      - {type: int, name: N, addr: {city: Berlin, cc: DE}}
  - id: ctc2
    clID: reg-a
    authInfo: pw-ctc2
    crDate: 2025-06-01T00:00:00Z
    trDate: 2025-12-20T00:00:00Z
    email: b@example.com
    postalInfo:
      - {type: int, name: N, addr: {city: Berlin, cc: DE}}
domains:
  - name: a.example
    clID: reg-a
    registrant: ctc1
    crDate: 2025-06-01T00:00:00Z
    exDate: 2026-06-01T00:00:00Z
    grace:
      - {type: renewPeriod, end: 2026-01-04T00:00:00Z}
      - {type: addPeriod, end: 2026-01-03T00:00:00Z}
  - name: b.example
    clID: reg-a
    registrant: ctc1
    crDate: 2025-12-30T00:00:00Z
    exDate: 2026-12-30T00:00:00Z
contactTransfers:
  - {contact: ctc1, to: reg-b, reDate: 2025-12-31T00:00:00Z}
messages:
  - clID: reg-a
    qDate: 2025-12-31T00:00:00Z
    msg: purged
    panData: {name: gone.example, result: true, date: 2025-12-31T00:00:00Z}
  - clID: reg-a
    qDate: 2025-12-31T00:00:00Z
    msg: Transfer requested.
    transfer: {object: contact, name: ctc1, trStatus: pending, reID: reg-b, reDate: 2025-12-31T00:00:00Z, acID: reg-a, acDate: 2026-01-05T00:00:00Z}
`

func TestLifecycleRoundTrip(t *testing.T) {
	s, err := Parse("x.yaml", []byte(lifeSeed))
	require.NoError(t, err)
	snap, err := s.Check(start, lifeOpts())
	require.NoError(t, err)
	r1 := store.New(lifeOpts())
	require.NoError(t, r1.Load(snap))
	snap1 := r1.Snapshot()

	// a.example keeps both explicit windows (sorted); b.example gets a derived addPeriod
	require.Len(t, snap1.Domains, 2)
	require.Len(t, snap1.Domains[0].Grace, 2)
	assert.Equal(t, store.RGPAddPeriod, snap1.Domains[0].Grace[0].Kind)
	require.Len(t, snap1.Domains[1].Grace, 1)
	require.Len(t, snap1.ContactTransfers, 1)
	assert.False(t, snap1.Contacts[1].TrDate.IsZero())
	require.NotNil(t, snap1.Messages[0].Pan)
	assert.True(t, snap1.Messages[1].Transfer.Contact)

	data, err := yaml.Marshal(FromSnapshot(snap1, false))
	require.NoError(t, err)
	for _, k := range []string{"grace:", "type: renewPeriod", "trDate:", "contactTransfers:", "panData:", "object: contact"} {
		assert.Contains(t, string(data), k)
	}
	back, err := Parse("e.yaml", data)
	require.NoError(t, err)
	snap2, err := back.Build(start)
	require.NoError(t, err)
	r2 := store.New(lifeOpts())
	require.NoError(t, r2.Load(snap2))
	assert.Equal(t, snap1, r2.Snapshot())
}

func TestLifecycleLiveStateRoundTrip(t *testing.T) {
	s, err := Parse("x.yaml", []byte(lifeSeed))
	require.NoError(t, err)
	snap, err := s.Build(start)
	require.NoError(t, err)
	r1 := store.New(lifeOpts())
	require.NoError(t, r1.Load(snap))
	_, err = r1.RenewDomain("reg-a", store.DomainRenew{Name: "b.example", CurExpDate: "2026-12-30", Period: "1", PeriodUnit: "y"})
	require.NoError(t, err)
	_, err = r1.ContactTransferRequest("reg-b", "ctc2", "pw-ctc2")
	require.NoError(t, err)
	snap1 := r1.Snapshot()
	require.Len(t, snap1.Domains[1].Grace, 2) // addPeriod + renewPeriod
	require.Len(t, snap1.ContactTransfers, 2)

	data, err := yaml.Marshal(FromSnapshot(snap1, false))
	require.NoError(t, err)
	back, err := Parse("e.yaml", data)
	require.NoError(t, err)
	snap2, err := back.Build(start)
	require.NoError(t, err)
	r2 := store.New(lifeOpts())
	require.NoError(t, r2.Load(snap2))
	// message IDs/queues continue from the loaded copy; compare the lifecycle-bearing parts
	assert.Equal(t, snap1.Domains, r2.Snapshot().Domains)
	assert.Equal(t, snap1.ContactTransfers, r2.Snapshot().ContactTransfers)
	assert.Equal(t, snap1.Contacts, r2.Snapshot().Contacts)
}

func TestOldSeedDerivesAddPeriod(t *testing.T) {
	old := `
contacts:
  - {id: ctc1, clID: reg-a, crDate: 2025-06-01T00:00:00Z, email: a@example.com, postalInfo: [{type: int, name: N, addr: {city: B, cc: DE}}]}
domains:
  - {name: new.example, clID: reg-a, registrant: ctc1, crDate: 2025-12-30T00:00:00Z, exDate: 2026-12-30T00:00:00Z}
  - {name: old.example, clID: reg-a, registrant: ctc1, crDate: 2025-06-01T00:00:00Z, exDate: 2026-06-01T00:00:00Z}
`
	s, err := Parse("old.yaml", []byte(old))
	require.NoError(t, err)
	snap, err := s.Check(start, lifeOpts())
	require.NoError(t, err)
	r := store.New(lifeOpts())
	require.NoError(t, r.Load(snap))
	out := r.Snapshot()
	require.Len(t, out.Domains[0].Grace, 1) // new.example
	assert.Equal(t, store.RGPAddPeriod, out.Domains[0].Grace[0].Kind)
	assert.Equal(t, time.Date(2025, 12, 30, 0, 0, 0, 0, time.UTC).Add(store.DefaultAddGrace), out.Domains[0].Grace[0].End)
	assert.Empty(t, out.Domains[1].Grace)

	// without the lifecycle options nothing is derived and the export has no lifecycle keys
	r0 := store.New(store.Options{Clock: simtime.New(start), Seed: 1})
	require.NoError(t, r0.Load(snap))
	data, err := yaml.Marshal(FromSnapshot(r0.Snapshot(), true))
	require.NoError(t, err)
	assert.NotContains(t, string(data), "grace")
	assert.NotContains(t, string(data), "contactTransfers")
}

func TestLifecycleBuildErrors(t *testing.T) {
	s, err := Parse("x.yaml", []byte("domains:\n  - name: x\n    grace: [{type: nope, end: 2026-01-02T00:00:00Z}]\n"))
	require.NoError(t, err)
	_, err = s.Build(start)
	require.Error(t, err)
	assert.Contains(t, err.Error(), `domain "x": grace[0].type:`)
}
