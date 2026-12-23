//go:build unit

package store

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const qDur = 40 * day

func qReg(t *testing.T, o Options) *Registry {
	t.Helper()
	if o.Quarantine == 0 {
		o.Quarantine = qDur
	}
	return newReg(t, o)
}

func qInfo(t *testing.T, r *Registry, clID string) (DomainView, error) {
	t.Helper()
	v, _, err := r.InfoDomain(clID, "example.com", nil, "")
	return v, err
}

func qKind(t *testing.T, err error, want Kind) {
	t.Helper()
	var e *Error
	require.ErrorAs(t, err, &e)
	assert.Equal(t, want, e.Kind)
}

// qQuarantined creates example.com for reg-a and deletes it into quarantine.
func qQuarantined(t *testing.T, r *Registry) time.Time {
	t.Helper()
	mustDomain(t, r, "reg-a", "example.com")
	pending, err := r.DeleteDomain("reg-a", "example.com")
	require.NoError(t, err)
	require.False(t, pending, "quarantine delete is answered as completed")
	return r.clock.Now()
}

func TestQuarantineEntry(t *testing.T) {
	r := qReg(t, Options{})
	t0 := qQuarantined(t, r)
	d := r.domains["example.com"]
	require.NotNil(t, d.Quarantine)
	assert.Equal(t, t0, d.Quarantine.Start)
	assert.Equal(t, t0.Add(qDur), d.Quarantine.End)
	assert.Equal(t, t0, d.DeleteAt)
	assert.Contains(t, d.Statuses, "pendingDelete")
	assert.NotContains(t, d.Statuses, "serverHold", "serverHold is derived in the view only")
	assert.True(t, d.DelDate.IsZero())
	require.NoError(t, r.CheckInvariants())

	v, err := qInfo(t, r, "reg-a")
	require.NoError(t, err)
	assert.True(t, v.Quarantined)
	assert.Contains(t, v.Statuses, "serverHold")
	assert.Contains(t, v.Statuses, "pendingDelete")
	assert.Equal(t, t0, v.QuarantineStart)
	assert.Equal(t, t0.Add(qDur), v.QuarantineEnd)
}

func TestQuarantineNotPurgedBeforeEndWithoutDeleteGrace(t *testing.T) {
	r := qReg(t, Options{DeleteGrace: 0})
	qQuarantined(t, r)
	r.clock.Advance(qDur - time.Second)
	r.Settle()
	require.Contains(t, r.domains, "example.com")
	r.clock.Advance(time.Second)
	r.Settle()
	assert.NotContains(t, r.domains, "example.com")
	require.NoError(t, r.CheckInvariants())
	// the name is registrable again
	mustDomain(t, r, "reg-b", "example.com")
}

func TestQuarantineOffUnchanged(t *testing.T) {
	r := newReg(t, Options{})
	mustDomain(t, r, "reg-a", "example.com")
	pending, err := r.DeleteDomain("reg-a", "example.com")
	require.NoError(t, err)
	assert.False(t, pending)
	assert.NotContains(t, r.domains, "example.com")
}

func TestQuarantineEndPollAlwaysOnce(t *testing.T) {
	for _, ev := range []PollEvents{0, PollPurge} {
		r := qReg(t, Options{PollEvents: ev})
		qQuarantined(t, r)
		count, _ := r.QueueHead("reg-a")
		assert.Zero(t, count, "entering quarantine queues nothing")
		r.clock.Advance(qDur)
		r.Settle()
		count, _ = r.QueueHead("reg-a")
		assert.Equal(t, 1, count, "pollEvents=%v", ev)
		head, _, ok := r.PollReq("reg-a")
		require.True(t, ok)
		assert.Contains(t, head.Text, "example.com")
		assert.Equal(t, qDur, head.QDate.Sub(r.clock.Now().Add(-qDur)))
		other, _ := r.QueueHead("reg-b")
		assert.Zero(t, other)
	}
}

func TestQuarantineEndPollTemplate(t *testing.T) {
	r := qReg(t, Options{PollTemplates: map[string]string{"quarantine_purge": "gone {name} {registrar}"}})
	qQuarantined(t, r)
	r.clock.Advance(qDur)
	r.Settle()
	head, _, ok := r.PollReq("reg-a")
	require.True(t, ok)
	assert.Equal(t, "gone example.com reg-a", head.Text)
}

func TestScheduledDeleteLifecycleActive(t *testing.T) {
	r := newReg(t, Options{ScheduledDelete: true})
	assert.True(t, r.lifecycleActive())
	mustDomain(t, r, "reg-a", "example.com")
	at := r.clock.Now().Add(10 * day)
	_, err := r.DeleteDomainOpts("reg-a", "example.com", DeleteOptions{Schedule: &at})
	require.NoError(t, err)
	r.clock.Advance(10 * day)
	r.Settle()
	assert.NotContains(t, r.domains, "example.com", "no quarantine: purged at DelDate")
}

func TestScheduledDeleteSchedule(t *testing.T) {
	r := qReg(t, Options{})
	v := mustDomain(t, r, "reg-a", "example.com")
	now := r.clock.Now()
	del := func(clID string, at time.Time) error {
		_, err := r.DeleteDomainOpts(clID, "example.com", DeleteOptions{Schedule: &at})
		return err
	}
	qKind(t, del("reg-a", now), KindRange)
	qKind(t, del("reg-a", now.Add(-day)), KindRange)
	qKind(t, del("reg-a", v.ExDate.Add(time.Second)), KindRange)
	qKind(t, del("reg-b", now.Add(day)), KindNotSponsor)

	require.NoError(t, del("reg-a", now.Add(5*day)))
	got, err := qInfo(t, r, "reg-a")
	require.NoError(t, err)
	assert.Equal(t, now.Add(5*day), got.ScheduledDelete)
	assert.NotContains(t, got.Statuses, "pendingDelete")
	assert.False(t, got.Quarantined)
	// a second schedule replaces the first
	require.NoError(t, del("reg-a", now.Add(7*day)))
	assert.Equal(t, now.Add(7*day), r.domains["example.com"].DelDate)
	require.NoError(t, r.CheckInvariants())

	// plain renew of an active scheduled domain is a normal renew
	_, err = r.RenewDomain("reg-a", DomainRenew{Name: "example.com", CurExpDate: v.ExDate.Format("2006-01-02")})
	require.NoError(t, err)
}

func TestScheduledDeleteProhibited(t *testing.T) {
	r := qReg(t, Options{})
	mustDomain(t, r, "reg-a", "example.com")
	r.domains["example.com"].Statuses = []string{"clientDeleteProhibited"}
	at := r.clock.Now().Add(day)
	_, err := r.DeleteDomainOpts("reg-a", "example.com", DeleteOptions{Schedule: &at})
	qKind(t, err, KindProhibited)
}

func TestScheduledDeleteCancel(t *testing.T) {
	r := qReg(t, Options{})
	mustDomain(t, r, "reg-a", "example.com")
	cancel := func(clID string) error {
		_, err := r.DeleteDomainOpts(clID, "example.com", DeleteOptions{Cancel: true})
		return err
	}
	qKind(t, cancel("reg-a"), KindProhibited) // nothing scheduled
	at := r.clock.Now().Add(5 * day)
	_, err := r.DeleteDomainOpts("reg-a", "example.com", DeleteOptions{Schedule: &at})
	require.NoError(t, err)
	qKind(t, cancel("reg-b"), KindNotSponsor)
	require.NoError(t, cancel("reg-a"))
	assert.True(t, r.domains["example.com"].DelDate.IsZero())
	r.clock.Advance(10 * day)
	r.Settle()
	assert.Contains(t, r.domains, "example.com", "cancelled delete never fires")

	qKind(t, cancel("reg-a"), KindProhibited)
	_, err = r.DeleteDomain("reg-a", "example.com")
	require.NoError(t, err)
	qKind(t, cancel("reg-a"), KindProhibited) // quarantined
	qKind(t, cancel("reg-b"), KindNotSponsor)
}

func TestScheduledDeleteFiresIntoQuarantineAtDelDate(t *testing.T) {
	r := qReg(t, Options{PollEvents: PollAll})
	mustDomain(t, r, "reg-a", "example.com")
	at := r.clock.Now().Add(5 * day)
	_, err := r.DeleteDomainOpts("reg-a", "example.com", DeleteOptions{Schedule: &at})
	require.NoError(t, err)
	r.clock.Advance(20 * day) // well past DelDate
	r.Settle()
	d := r.domains["example.com"]
	require.NotNil(t, d.Quarantine)
	assert.Equal(t, at, d.Quarantine.Start, "stamped with the event time")
	assert.Equal(t, at.Add(qDur), d.Quarantine.End)
	assert.True(t, d.DelDate.IsZero())
	count, _ := r.QueueHead("reg-a")
	assert.Zero(t, count, "executing a scheduled delete queues nothing")
	require.NoError(t, r.CheckInvariants())
}

func TestScheduledDeleteJumpThroughQuarantine(t *testing.T) {
	r := qReg(t, Options{})
	mustDomain(t, r, "reg-a", "example.com")
	at := r.clock.Now().Add(5 * day)
	_, err := r.DeleteDomainOpts("reg-a", "example.com", DeleteOptions{Schedule: &at})
	require.NoError(t, err)
	r.clock.Advance(100 * day)
	r.Settle()
	assert.NotContains(t, r.domains, "example.com")
	count, _ := r.QueueHead("reg-a")
	assert.Equal(t, 1, count)
}

func TestQuarantineExpiryEntersQuarantine(t *testing.T) {
	r := qReg(t, Options{ExDateMode: ExDateExpire})
	v := mustDomain(t, r, "reg-a", "example.com")
	r.clock.Advance(v.ExDate.Sub(r.clock.Now()) + day)
	r.Settle()
	d := r.domains["example.com"]
	require.NotNil(t, d.Quarantine)
	assert.Equal(t, v.ExDate, d.Quarantine.Start)
	require.NoError(t, r.CheckInvariants())

	// without quarantine, expiry still purges at exDate
	r2 := newReg(t, Options{ExDateMode: ExDateExpire})
	v2 := mustDomain(t, r2, "reg-a", "example.com")
	r2.clock.Advance(v2.ExDate.Sub(r2.clock.Now()))
	r2.Settle()
	assert.NotContains(t, r2.domains, "example.com")
}

func TestQuarantineRestoreExpiryOriginRollsForward(t *testing.T) {
	r := qReg(t, Options{ExDateMode: ExDateExpire})
	v := mustDomain(t, r, "reg-a", "example.com")
	r.clock.Advance(v.ExDate.Sub(r.clock.Now()) + 10*day)
	r.Settle()
	require.NotNil(t, r.domains["example.com"].Quarantine)
	// exDate is 10 days in the past: curExpDate + 1y lands in the future
	got, err := r.RenewDomain("reg-a", DomainRenew{Name: "example.com", CurExpDate: v.ExDate.Format("2006-01-02")})
	require.NoError(t, err)
	assert.True(t, got.ExDate.After(r.clock.Now()))
	assert.Equal(t, AddMonths(v.ExDate, 12), got.ExDate)
	r.Settle()
	assert.Nil(t, r.domains["example.com"].Quarantine)
	require.NoError(t, r.CheckInvariants())
}

func TestQuarantineInfoAndCheck(t *testing.T) {
	r := qReg(t, Options{})
	qQuarantined(t, r)
	_, err := qInfo(t, r, "reg-b")
	qKind(t, err, KindNotFound)
	_, _, err = r.InfoDomain("reg-b", "example.com", ptr("x"), "")
	qKind(t, err, KindNotFound)
	for range 2 {
		res := r.CheckDomains([]string{"example.com"})
		require.Len(t, res, 1)
		assert.False(t, res[0].Avail)
		assert.Equal(t, "In quarantine", res[0].Reason)
	}
}

func TestQuarantineProhibitsUpdateTransferDelete(t *testing.T) {
	r := qReg(t, Options{TransferWindow: day})
	qQuarantined(t, r)
	_, err := r.UpdateDomain("reg-a", DomainUpdate{Name: "example.com", AddStatus: []string{"clientHold"}})
	qKind(t, err, KindProhibited)
	_, err = r.DeleteDomain("reg-a", "example.com")
	qKind(t, err, KindProhibited)
	_, err = r.TransferRequest("reg-b", DomainTransferReq{Name: "example.com", AuthInfo: ptr(r.domains["example.com"].AuthInfo)})
	qKind(t, err, KindProhibited)
}

func TestQuarantineRestoreByRenew(t *testing.T) {
	r := qReg(t, Options{})
	mustRegistrant(t, r, "regc1")
	v, err := r.CreateDomain("reg-a", DomainCreate{Name: "example.com", Registrant: "regc1", Period: "2"})
	require.NoError(t, err)
	_, err = r.UpdateDomain("reg-a", DomainUpdate{Name: "example.com", AddStatus: []string{"clientTransferProhibited"}})
	require.NoError(t, err)
	_, err = r.DeleteDomain("reg-a", "example.com")
	require.NoError(t, err)
	r.clock.Advance(10 * day)
	cur := v.ExDate.Format("2006-01-02")

	_, err = r.RenewDomain("reg-b", DomainRenew{Name: "example.com", CurExpDate: cur})
	qKind(t, err, KindNotSponsor)
	_, err = r.RenewDomain("reg-a", DomainRenew{Name: "example.com", CurExpDate: "2020-01-01"})
	require.Error(t, err)
	assert.NotNil(t, r.domains["example.com"].Quarantine)

	got, err := r.RenewDomain("reg-a", DomainRenew{Name: "example.com", CurExpDate: cur})
	require.NoError(t, err)
	assert.Equal(t, AddMonths(v.ExDate, 12), got.ExDate)
	assert.NotContains(t, got.Statuses, "pendingDelete")
	assert.NotContains(t, got.Statuses, "serverHold")
	assert.Contains(t, got.Statuses, "clientTransferProhibited")
	assert.Equal(t, "reg-a", got.ClID)
	assert.Equal(t, "regc1", got.Registrant)
	assert.False(t, got.Quarantined)
	require.NoError(t, r.CheckInvariants())
	// the old end no longer purges
	r.clock.Advance(qDur)
	r.Settle()
	assert.Contains(t, r.domains, "example.com")
}

func TestQuarantineRenewPurgedOrUnknown(t *testing.T) {
	r := qReg(t, Options{})
	qQuarantined(t, r)
	r.clock.Advance(qDur)
	r.Settle()
	_, err := r.RenewDomain("reg-a", DomainRenew{Name: "example.com", CurExpDate: "2027-01-15"})
	qKind(t, err, KindNotFound)
	_, err = r.RenewDomain("reg-a", DomainRenew{Name: "never.com", CurExpDate: "2027-01-15"})
	qKind(t, err, KindNotFound)
}

func TestInvariantsQuarantineRules(t *testing.T) {
	r := qReg(t, Options{})
	qQuarantined(t, r)
	require.NoError(t, r.CheckInvariants())

	bad := cloneDomain(r.domains["example.com"])
	bad.Quarantine = &QuarantineState{Start: bad.DeleteAt, End: bad.DeleteAt.Add(day)}
	bad.RGP = &RGPState{Status: RGPRedemptionPeriod}
	r.domains["example.com"] = bad
	assert.Error(t, r.CheckInvariants(), "quarantine with RGP")

	bad = cloneDomain(bad)
	bad.RGP = nil
	bad.DelDate = bad.DeleteAt.Add(day)
	r.domains["example.com"] = bad
	assert.Error(t, r.CheckInvariants(), "DelDate with pendingDelete")

	bad = cloneDomain(bad)
	bad.DelDate = time.Time{}
	bad.Statuses = nil
	r.domains["example.com"] = bad
	assert.Error(t, r.CheckInvariants(), "quarantine without pendingDelete")
}

func TestQuarantineSnapshotLoad(t *testing.T) {
	o := Options{ScheduledDelete: true}
	r := qReg(t, o)
	mustDomain(t, r, "reg-a", "sched.example")
	at := r.clock.Now().Add(10 * day)
	_, err := r.DeleteDomainOpts("reg-a", "sched.example", DeleteOptions{Schedule: &at})
	require.NoError(t, err)
	mustDomain(t, r, "reg-a", "example.com")
	_, err = r.DeleteDomain("reg-a", "example.com")
	require.NoError(t, err)
	snap := r.Snapshot()

	r2 := qReg(t, o)
	require.NoError(t, r2.Load(snap))
	for _, n := range []string{"sched.example", "example.com"} {
		a, b := r.domains[n], r2.domains[n]
		assert.Equal(t, a.DelDate, b.DelDate)
		assert.Equal(t, a.Quarantine, b.Quarantine)
		assert.Equal(t, a.DeleteAt, b.DeleteAt)
	}
	r2.clock.Advance(10 * day)
	r2.Settle()
	assert.NotNil(t, r2.domains["sched.example"].Quarantine, "loaded schedule fires")

	bad := func(mut func(d *SnapDomain), want string) {
		s := r.Snapshot()
		for i := range s.Domains {
			if s.Domains[i].Name == "sched.example" || s.Domains[i].Name == "example.com" {
				mut(&s.Domains[i])
			}
		}
		err := qReg(t, o).Load(s)
		require.Error(t, err)
		assert.Contains(t, err.Error(), want)
	}
	bad(func(d *SnapDomain) {
		if d.Name == "example.com" {
			d.Statuses = nil
			d.DeleteAt = time.Time{}
		}
	}, "quarantine")
	bad(func(d *SnapDomain) {
		if d.Name == "sched.example" {
			d.Statuses = []string{"pendingDelete"}
			d.DeleteAt = d.CrDate
		}
	}, "scheduledDelete")
}
