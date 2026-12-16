//go:build unit

package store

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func loadBase(now time.Time) Snapshot {
	return Snapshot{
		Contacts: []SnapContact{{
			ID: "ctc1", ClID: "reg-a", CrDate: now.Add(-1000 * day), Email: "a@example.com",
			Postal: []PostalInfo{{Type: "int", Name: "N", Addr: Addr{City: "Berlin", CC: "DE"}}},
		}},
	}
}

func loadDom(cr, ex time.Time) SnapDomain {
	return SnapDomain{Name: "example.com", ClID: "reg-a", CrDate: cr, ExDate: ex, Registrant: "ctc1"}
}

func TestLoadGraceRequiresMode(t *testing.T) {
	r := newReg(t, Options{})
	now := r.clock.Now()
	s := loadBase(now)
	d := loadDom(now.Add(-day), now.Add(300*day))
	d.Grace = []GraceWindow{{Kind: RGPRenewPeriod, End: now.Add(day)}}
	s.Domains = []SnapDomain{d}
	err := r.Load(s)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "requires RGP mode and grace")
}

func TestLoadGraceValidationAndOrder(t *testing.T) {
	now := time.Date(2026, 1, 15, 10, 0, 0, 0, time.UTC)
	bad := map[string][]GraceWindow{
		"unknown":   {{Kind: "bogus", End: now.Add(day)}},
		"duplicate": {{Kind: RGPAddPeriod, End: now.Add(day)}, {Kind: RGPAddPeriod, End: now.Add(2 * day)}},
	}
	for name, ws := range bad {
		t.Run(name, func(t *testing.T) {
			r := newReg(t, Options{RGP: true, Grace: true})
			s := loadBase(now)
			d := loadDom(now.Add(-day), now.Add(300*day))
			d.Grace = ws
			s.Domains = []SnapDomain{d}
			require.Error(t, r.Load(s))
		})
	}
	t.Run("pendingDelete", func(t *testing.T) {
		r := newReg(t, Options{RGP: true, Grace: true})
		s := loadBase(now)
		d := loadDom(now.Add(-day), now.Add(300*day))
		d.Statuses = []string{"pendingDelete"}
		d.Grace = []GraceWindow{{Kind: RGPAddPeriod, End: now.Add(day)}}
		s.Domains = []SnapDomain{d}
		require.Error(t, r.Load(s))
	})
	t.Run("sorted", func(t *testing.T) {
		r := newReg(t, Options{RGP: true, Grace: true})
		s := loadBase(now)
		d := loadDom(now.Add(-day), now.Add(300*day))
		d.Grace = []GraceWindow{{Kind: RGPTransferPeriod, End: now.Add(day)}, {Kind: RGPAddPeriod, End: now.Add(day)}}
		s.Domains = []SnapDomain{d}
		require.NoError(t, r.Load(s))
		g := r.domains["example.com"].Grace
		require.Len(t, g, 2)
		assert.Equal(t, RGPAddPeriod, g[0].Kind)
		assert.Equal(t, RGPTransferPeriod, g[1].Kind)
	})
}

func TestLoadGraceDerivation(t *testing.T) {
	now := time.Date(2026, 1, 15, 10, 0, 0, 0, time.UTC)
	mk := func(o Options, cr, tr time.Time) *Registry {
		r := newReg(t, o)
		s := loadBase(now)
		d := loadDom(cr, now.Add(300*day))
		d.TrDate = tr
		s.Domains = []SnapDomain{d}
		require.NoError(t, r.Load(s))
		return r
	}
	t.Run("addPeriod and transferPeriod derived", func(t *testing.T) {
		r := mk(Options{RGP: true, Grace: true}, now.Add(-3*day), now.Add(-2*day))
		g := r.domains["example.com"].Grace
		require.Len(t, g, 2)
		assert.Equal(t, GraceWindow{Kind: RGPAddPeriod, End: now.Add(-3 * day).Add(DefaultAddGrace)}, g[0])
		assert.Equal(t, GraceWindow{Kind: RGPTransferPeriod, End: now.Add(-2 * day).Add(DefaultTransferGrace)}, g[1])
	})
	t.Run("past windows not derived", func(t *testing.T) {
		r := mk(Options{RGP: true, Grace: true}, now.Add(-100*day), time.Time{})
		assert.Nil(t, r.domains["example.com"].Grace)
	})
	t.Run("grace off", func(t *testing.T) {
		r := mk(Options{RGP: true}, now.Add(-day), now.Add(-day))
		assert.Nil(t, r.domains["example.com"].Grace)
	})
}

func TestSnapshotFiltersEndedGraceAndNeverExpires(t *testing.T) {
	r := graceReg(t, Options{ExDateMode: ExDateAutoRenew, PollEvents: PollAll})
	r.clock.Advance(10 * day) // add window ended but not yet pruned (no command ran)
	before := r.nextMsg
	s := r.Snapshot()
	require.Len(t, s.Domains, 1)
	assert.Empty(t, s.Domains[0].Grace)
	assert.Len(t, r.domains["example.com"].Grace, 1, "Snapshot must not prune")
	assert.Equal(t, before, r.nextMsg)
}

func TestLoadContactTrDateAndPendingTransfer(t *testing.T) {
	now := time.Date(2026, 1, 15, 10, 0, 0, 0, time.UTC)
	off := newReg(t, Options{})
	s := loadBase(now)
	s.Contacts[0].TrDate = now.Add(-day)
	err := off.Load(s)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "requires contact transfer")

	off = newReg(t, Options{})
	s = loadBase(now)
	s.ContactTransfers = []SnapContactTransfer{{Contact: "ctc1", ReID: "reg-b", ReDate: now}}
	err = off.Load(s)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "requires contact transfer")

	on := newReg(t, Options{ContactTransfer: true, TransferWindow: 5 * day})
	s = loadBase(now)
	s.Contacts[0].TrDate = now.Add(-day)
	s.ContactTransfers = []SnapContactTransfer{{Contact: "ctc1", ReID: "reg-b", ReDate: now}}
	require.NoError(t, on.Load(s))
	assert.Equal(t, now.Add(5*day), on.nextTransfer)
	snap := on.Snapshot()
	assert.Equal(t, s.ContactTransfers, snap.ContactTransfers)
	assert.Equal(t, now.Add(-day), snap.Contacts[0].TrDate)
	assert.NotContains(t, snap.Contacts[0].Statuses, "pendingTransfer")
	// lazy auto-approve on the next command
	on.clock.Advance(6 * day)
	require.Contains(t, on.contacts["ctc1"].Statuses, "pendingTransfer")
	on.Settle()
	assert.Equal(t, "reg-b", on.contacts["ctc1"].ClID)
	require.NoError(t, on.CheckInvariants())
}

func TestLoadPanMessageRoundTrip(t *testing.T) {
	r := newReg(t, Options{})
	now := r.clock.Now()
	s := loadBase(now)
	s.Messages = []SnapMessage{{ClID: "reg-a", Text: "purged", Pan: &PanView{Name: "x.com", Result: true, Date: now}}}
	require.NoError(t, r.Load(s))
	out := r.Snapshot()
	require.Len(t, out.Messages, 1)
	assert.Equal(t, s.Messages[0].Pan, out.Messages[0].Pan)
}

func TestLoadPastExDateReplaysLazily(t *testing.T) {
	// reference: created at t0 and stepped through 400 days
	ref := exReg(t, ExDateAutoRenew, Options{RGP: true, Grace: true, PollEvents: PollAutoRenew})
	crDate := ref.domains["example.com"].CrDate
	exDate := ref.domains["example.com"].ExDate
	settle(ref, 400*day)

	// seeded: clock already at t0+400d, domain exDate in the past
	r := newReg(t, Options{ExDateMode: ExDateAutoRenew, RGP: true, Grace: true, PollEvents: PollAutoRenew})
	r.clock.Advance(400 * day)
	s := loadBase(r.clock.Now())
	d := loadDom(crDate, exDate)
	d.UpDate = time.Time{}
	d.Grace = []GraceWindow{{Kind: RGPAddPeriod, End: crDate.Add(DefaultAddGrace)}}
	s.Domains = []SnapDomain{d}
	require.NoError(t, r.Load(s))

	// nothing changed at load
	assert.Equal(t, exDate, r.domains["example.com"].ExDate)
	assert.Equal(t, 0, r.nextMsg)

	r.Settle()
	got, want := r.domains["example.com"], ref.domains["example.com"]
	assert.Equal(t, want.ExDate, got.ExDate)
	assert.True(t, got.ExDate.After(r.clock.Now()))
	assert.Equal(t, want.UpDate, got.UpDate)
	var gq, wq []time.Time
	for _, m := range r.queues["reg-a"] {
		gq = append(gq, m.QDate)
	}
	for _, m := range ref.queues["reg-a"] {
		wq = append(wq, m.QDate)
	}
	require.Len(t, gq, 1)
	assert.Equal(t, exDate, gq[0])
	assert.Equal(t, wq, gq)
	require.NoError(t, r.CheckInvariants())
}

func TestCheckDoesNotMutateViaSnapshotLoadRoundTrip(t *testing.T) {
	r := graceReg(t, Options{})
	snap := r.Snapshot()
	r2 := newReg(t, Options{RGP: true, Grace: true})
	require.NoError(t, r2.Load(snap))
	assert.Equal(t, snap, r2.Snapshot())
}
