//go:build unit

package store

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func natReg(t *testing.T, o Options) *Registry {
	t.Helper()
	o.ScheduledDelete, o.ScheduledDeleteLocks = true, true
	return newReg(t, o)
}

func natSchedule(t *testing.T, r *Registry) DomainView {
	t.Helper()
	v := mustDomain(t, r, "reg-a", "example.com")
	_, err := r.DeleteDomainOpts("reg-a", "example.com", DeleteOptions{AtExpiry: true})
	require.NoError(t, err)
	return v
}

func TestAtExpirySchedulesAndShowsPendingDelete(t *testing.T) {
	r := natReg(t, Options{})
	v := natSchedule(t, r)
	assert.Equal(t, v.ExDate, r.domains["example.com"].DelDate)
	got, _, err := r.InfoDomain("reg-a", "example.com", nil, "")
	require.NoError(t, err)
	assert.Contains(t, got.Statuses, "pendingDelete")
	assert.NotContains(t, got.Statuses, "ok")
	assert.NotContains(t, r.domains["example.com"].Statuses, "pendingDelete", "derived, never stored")
	require.NoError(t, r.CheckInvariants())
}

func TestAtExpiryPurgesAtExDate(t *testing.T) {
	r := natReg(t, Options{ExDateMode: ExDateAutoRenew})
	v := natSchedule(t, r)
	r.clock.Advance(v.ExDate.Sub(r.clock.Now()))
	_, _, err := r.InfoDomain("reg-a", "example.com", nil, "")
	qKind(t, err, KindNotFound)
	_, n, ok := r.PollReq("reg-a")
	assert.False(t, ok, "no autorenew poll message, count %d", n)
}

func TestAtExpiryPurgesWithoutExDateMode(t *testing.T) {
	r := natReg(t, Options{})
	v := natSchedule(t, r)
	r.clock.Advance(v.ExDate.Sub(r.clock.Now()) - time.Second)
	_, _, err := r.InfoDomain("reg-a", "example.com", nil, "")
	require.NoError(t, err)
	r.clock.Advance(time.Second)
	_, _, err = r.InfoDomain("reg-a", "example.com", nil, "")
	qKind(t, err, KindNotFound)
}

func TestAtExpirySecondAndLocks(t *testing.T) {
	r := natReg(t, Options{})
	natSchedule(t, r)
	_, err := r.DeleteDomainOpts("reg-a", "example.com", DeleteOptions{AtExpiry: true})
	qKind(t, err, KindProhibited)
	_, err = r.RenewDomain("reg-a", DomainRenew{Name: "example.com", CurExpDate: r.domains["example.com"].ExDate.Format("2006-01-02")})
	qKind(t, err, KindProhibited)
	pw := r.domains["example.com"].AuthInfo
	_, err = r.TransferRequest("reg-b", DomainTransferReq{Name: "example.com", AuthInfo: &pw})
	qKind(t, err, KindProhibited)
	// update and info keep working
	_, err = r.UpdateDomain("reg-a", DomainUpdate{Name: "example.com", AddStatus: []string{"clientHold"}})
	require.NoError(t, err)
}

func TestAtExpiryPlainDeleteWins(t *testing.T) {
	r := natReg(t, Options{})
	natSchedule(t, r)
	_, err := r.DeleteDomainOpts("reg-a", "example.com", DeleteOptions{})
	require.NoError(t, err)
	_, _, err = r.InfoDomain("reg-a", "example.com", nil, "")
	qKind(t, err, KindNotFound)
}

func TestAtExpiryPlainDeleteClearsScheduleInOtherBranches(t *testing.T) {
	for name, o := range map[string]Options{
		"deleteGrace": {DeleteGrace: 5 * day},
		"rgp":         {RGP: true},
		"quarantine":  {Quarantine: qDur},
	} {
		t.Run(name, func(t *testing.T) {
			r := natReg(t, o)
			natSchedule(t, r)
			_, err := r.DeleteDomainOpts("reg-a", "example.com", DeleteOptions{})
			require.NoError(t, err)
			assert.True(t, r.domains["example.com"].DelDate.IsZero())
			require.NoError(t, r.CheckInvariants())
		})
	}
}

func TestAtExpiryRenewWorksWithoutLocks(t *testing.T) {
	r := newReg(t, Options{ScheduledDelete: true})
	v := mustDomain(t, r, "reg-a", "example.com")
	_, err := r.DeleteDomainOpts("reg-a", "example.com", DeleteOptions{AtExpiry: true})
	require.NoError(t, err)
	_, err = r.RenewDomain("reg-a", DomainRenew{Name: "example.com", CurExpDate: v.ExDate.Format("2006-01-02")})
	require.NoError(t, err)
}

func TestAtExpiryExDateNotFuture(t *testing.T) {
	r := natReg(t, Options{})
	v := mustDomain(t, r, "reg-a", "example.com")
	r.clock.Advance(v.ExDate.Sub(r.clock.Now()) + day)
	_, err := r.DeleteDomainOpts("reg-a", "example.com", DeleteOptions{AtExpiry: true})
	qKind(t, err, KindRange)
}
