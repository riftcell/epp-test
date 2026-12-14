//go:build unit

package seed

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	"github.com/riftcell/epp-test/internal/eppsim/simtime"
	"github.com/riftcell/epp-test/internal/eppsim/store"
)

var start = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

func loadSeed(t *testing.T, name string) *Seed {
	t.Helper()
	s, err := LoadFile(filepath.Join("testdata", name))
	require.NoError(t, err)
	return s
}

func opts() store.Options { return store.Options{Clock: simtime.New(start), Seed: 1} }

func TestParseFull(t *testing.T) {
	s := loadSeed(t, "full.yaml")
	assert.Equal(t, "contacts=2 hosts=3 domains=4 transfers=1 messages=3", s.Counts())
}

func TestParseUnknownKey(t *testing.T) {
	_, err := LoadFile(filepath.Join("testdata", "unknown_key.yaml"))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unknown_key.yaml")
	assert.Contains(t, err.Error(), "line ")
	assert.Contains(t, err.Error(), "expiry")
}

func TestParseEmpty(t *testing.T) {
	_, err := Parse("empty.yaml", nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "empty seed")
}

func TestParseInformationalKeys(t *testing.T) {
	s, err := Parse("x.yaml", []byte("clock: {start: a, now: b, mode: frozen}\nmessages:\n  - id: \"7\"\n    clID: r\n    msg: m\n"))
	require.NoError(t, err)
	require.Len(t, s.Messages, 1)
}

func TestParseJSON(t *testing.T) {
	s, err := Parse("body.json", []byte(`{"contacts":[{"id":"con1","clID":"r"}]}`))
	require.NoError(t, err)
	assert.Equal(t, "con1", s.Contacts[0].ID)
}

func TestBuildDefaults(t *testing.T) {
	snap, err := loadSeed(t, "full.yaml").Build(start)
	require.NoError(t, err)
	byName := map[string]store.SnapDomain{}
	for _, d := range snap.Domains {
		byName[d.Name] = d
	}
	d := byName["b.example"]
	assert.Equal(t, start, d.CrDate)
	assert.Equal(t, store.AddMonths(start, 12), d.ExDate)
	assert.Equal(t, start.Add(5*24*time.Hour), d.DeleteAt)
	assert.Equal(t, "", byName["a.example"].AuthInfo)
	assert.Equal(t, time.Date(2025, 6, 1, 0, 0, 0, 0, time.UTC), byName["a.example"].CrDate)
	require.Len(t, snap.Transfers, 1)
	assert.Equal(t, 24, snap.Transfers[0].Months)
	assert.Equal(t, start, snap.Transfers[0].ReDate)
	assert.Equal(t, "reg-b", snap.Transfers[0].ReID)
	require.Len(t, snap.Messages, 3)
	assert.Equal(t, start, snap.Messages[1].QDate)
	assert.Equal(t, "s3cretAuth", snap.Contacts[0].AuthInfo)
	require.NotNil(t, snap.Contacts[0].Voice)
	assert.Equal(t, "12", snap.Contacts[0].Voice.Ext)
	assert.Nil(t, snap.Contacts[1].Voice)
}

func TestBuildBadRefs(t *testing.T) {
	_, err := loadSeed(t, "bad_refs.yaml").Build(start)
	require.Error(t, err)
	msg := err.Error()
	assert.Contains(t, msg, `domain "nore.example": registrant:`)
	assert.Contains(t, msg, `domain "nons.example": ns:`)
	assert.Contains(t, msg, `domain "baddate.example": exDate:`)
	assert.Contains(t, msg, `host "ns1.a.example": addrs:`)
}

func TestCheck(t *testing.T) {
	snap, err := loadSeed(t, "full.yaml").Check(start, opts())
	require.NoError(t, err)
	assert.Len(t, snap.Domains, 4)

	s, err := Parse("inv.yaml", []byte(`
contacts:
  - {id: con1, clID: r, email: a@example.com, postalInfo: [{type: int, name: N, addr: {city: B, cc: DE}}]}
domains:
  - {name: a.example, clID: r, registrant: con1, statuses: [pendingDelete, clientDeleteProhibited]}
`))
	require.NoError(t, err)
	_, err = s.Check(start, opts())
	require.Error(t, err)
}

func TestExportRoundTrip(t *testing.T) {
	snap, err := loadSeed(t, "full.yaml").Check(start, opts())
	require.NoError(t, err)
	r1 := store.New(opts())
	require.NoError(t, r1.Load(snap))
	snap1 := r1.Snapshot()

	out := FromSnapshot(snap1, true)
	for _, c := range out.Contacts {
		assert.Equal(t, MaskedAuthInfo, c.AuthInfo)
	}
	for _, d := range out.Domains {
		assert.Equal(t, MaskedAuthInfo, d.AuthInfo)
	}
	data, err := yaml.Marshal(out)
	require.NoError(t, err)

	back, err := Parse("export.yaml", data)
	require.NoError(t, err)
	snap2b, err := back.Build(start)
	require.NoError(t, err)
	r2 := store.New(opts())
	require.NoError(t, r2.Load(snap2b))
	snap2 := r2.Snapshot()

	scrub := func(s *store.Snapshot) {
		for i := range s.Contacts {
			s.Contacts[i].AuthInfo = ""
		}
		for i := range s.Domains {
			s.Domains[i].AuthInfo = ""
		}
		for i := range s.Messages {
			s.Messages[i].ID = 0
		}
	}
	scrub(&snap1)
	scrub(&snap2)
	assert.Equal(t, snap1, snap2)
}

const dsRGPSeed = `
contacts:
  - {id: con1, clID: r, email: a@example.com, postalInfo: [{type: int, name: N, addr: {city: B, cc: DE}}]}
domains:
  - name: a.example
    clID: r
    registrant: con1
    dsData: [{keyTag: 12345, alg: 3, digestType: 1, digest: 49FD46E6C4B45C55D4AC49FD46E6C4B45C55D4AC}]
    maxSigLife: 604800
    statuses: [pendingDelete]
    deleteAt: "-3d"
    rgp: {status: pendingRestore, resTime: "-1d"}
  - {name: plain.example, clID: r, registrant: con1}
`

func rgpOpts() store.Options {
	o := opts()
	o.RGP = true
	o.MaxDSRecords = 8
	return o
}

func TestBuildDSAndRGP(t *testing.T) {
	s, err := Parse("x.yaml", []byte(dsRGPSeed))
	require.NoError(t, err)
	snap, err := s.Build(start)
	require.NoError(t, err)
	d := snap.Domains[0]
	require.Len(t, d.DS, 1)
	assert.Equal(t, 604800, d.MaxSigLife)
	assert.Equal(t, store.RGPPendingRestore, d.RGP.Status)
	assert.Equal(t, start.Add(-24*time.Hour), d.RGP.ResTime)
	assert.Equal(t, start.Add(-72*time.Hour), d.DeleteAt)

	_, err = s.Check(start, rgpOpts())
	require.NoError(t, err)
	_, err = s.Check(start, opts())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "requires RGP mode (--rgp)")
}

func TestParseRGPUnknownKeys(t *testing.T) {
	base := "domains:\n  - name: a.example\n    %s\n"
	for _, frag := range []string{
		"rgp: {status: redemptionPeriod, foo: 1}",
		"dsData: [{keyTag: 1, alg: 3, digestType: 1, digest: AA, foo: 1}]",
	} {
		_, err := Parse("x.yaml", []byte(fmt.Sprintf(base, frag)))
		require.Error(t, err, frag)
	}
}

func TestBuildBadRGPDate(t *testing.T) {
	s, err := Parse("x.yaml", []byte("domains:\n  - name: x\n    rgp: {status: pendingDelete, pendingDeleteStart: bad}\n"))
	require.NoError(t, err)
	_, err = s.Build(start)
	require.Error(t, err)
	assert.Contains(t, err.Error(), `domain "x": rgp.pendingDeleteStart:`)
}

func TestExportRoundTripDNSSECAndRGP(t *testing.T) {
	s, err := Parse("x.yaml", []byte(dsRGPSeed))
	require.NoError(t, err)
	snap, err := s.Check(start, rgpOpts())
	require.NoError(t, err)
	r1 := store.New(rgpOpts())
	require.NoError(t, r1.Load(snap))
	snap1 := r1.Snapshot()
	data, err := yaml.Marshal(FromSnapshot(snap1, false))
	require.NoError(t, err)
	for _, k := range []string{"dsData:", "maxSigLife:", "rgp:", "status: pendingRestore", "resTime:"} {
		assert.Contains(t, string(data), k)
	}
	back, err := Parse("e.yaml", data)
	require.NoError(t, err)
	assert.Nil(t, back.Domains[1].RGP)
	assert.Empty(t, back.Domains[1].DSData)
	snap2b, err := back.Build(start)
	require.NoError(t, err)
	r2 := store.New(rgpOpts())
	require.NoError(t, r2.Load(snap2b))
	assert.Equal(t, snap1, r2.Snapshot())
}
