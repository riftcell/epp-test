//go:build unit

package store

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func graceReg(t *testing.T, o Options) *Registry {
	t.Helper()
	o.RGP, o.Grace = true, true
	return xferFixture(t, o)
}

func statusesOf(t *testing.T, r *Registry, clID string) []string {
	t.Helper()
	v, _, err := r.InfoDomain(clID, "example.com", nil, "")
	require.NoError(t, err)
	return v.RGPStatuses
}

func renewNow(r *Registry) error {
	v, _, _ := r.InfoDomain("reg-a", "example.com", nil, "")
	_, err := r.RenewDomain("reg-a", DomainRenew{Name: "example.com", CurExpDate: v.ExDate.Format("2006-01-02"), Period: "1", PeriodUnit: "y"})
	return err
}

func TestGraceOpenersAndPrune(t *testing.T) {
	r := graceReg(t, Options{})
	assert.Equal(t, []string{RGPAddPeriod}, statusesOf(t, r, "reg-a"))
	r.clock.Advance(2 * day)
	require.NoError(t, renewNow(r))
	assert.Equal(t, []string{RGPAddPeriod, RGPRenewPeriod}, statusesOf(t, r, "reg-a"))
	first := r.domains["example.com"].Grace[1].End
	r.clock.Advance(day)
	require.NoError(t, renewNow(r))
	assert.True(t, r.domains["example.com"].Grace[1].End.After(first))
	assert.Len(t, r.domains["example.com"].Grace, 2)
	r.clock.Advance(3 * day) // day 6: add lapsed (5d), renew (day3+5=8) active
	assert.Equal(t, []string{RGPRenewPeriod}, statusesOf(t, r, "reg-a"))
	r.clock.Advance(10 * day)
	assert.Empty(t, statusesOf(t, r, "reg-a"))
	assert.Nil(t, r.domains["example.com"].Grace)
	require.NoError(t, r.CheckInvariants())
}

func TestGraceOffNoWindows(t *testing.T) {
	r := xferFixture(t, Options{RGP: true})
	assert.Nil(t, r.domains["example.com"].Grace)
	require.NoError(t, renewNow(r))
	assert.Nil(t, r.domains["example.com"].Grace)
	assert.Empty(t, statusesOf(t, r, "reg-a"))
}

func TestGraceDeleteInAddPeriodPurges(t *testing.T) {
	r := graceReg(t, Options{})
	pending, err := r.DeleteDomain("reg-a", "example.com")
	// subordinate host ns1.example.com blocks delete first (2305)
	var e *Error
	require.ErrorAs(t, err, &e)
	assert.Equal(t, KindAssociation, e.Kind)
	assert.False(t, pending)
	r.mu.Lock()
	delete(r.hosts, "ns1.example.com")
	r.mu.Unlock()
	pending, err = r.DeleteDomain("reg-a", "example.com")
	require.NoError(t, err)
	assert.False(t, pending)
	_, _, err = r.InfoDomain("reg-a", "example.com", nil, "")
	require.ErrorAs(t, err, &e)
	assert.Equal(t, KindNotFound, e.Kind)
}

func TestGraceDeleteAfterAddPeriodGoesRedemption(t *testing.T) {
	r := graceReg(t, Options{})
	delete(r.hosts, "ns1.example.com")
	r.clock.Advance(6 * day)
	require.NoError(t, renewNow(r))
	exBefore := r.domains["example.com"].ExDate
	pending, err := r.DeleteDomain("reg-a", "example.com")
	require.NoError(t, err)
	assert.True(t, pending)
	d := r.domains["example.com"]
	assert.Nil(t, d.Grace)
	assert.Equal(t, exBefore, d.ExDate)
	assert.Equal(t, []string{RGPRedemptionPeriod}, statusesOf(t, r, "reg-a"))
}

func TestGraceTransferWindowUsesAt(t *testing.T) {
	r := graceReg(t, Options{TransferWindow: 3 * day})
	r.clock.Advance(10 * day)
	_, err := xreq(r, "reg-b", "pw-ex", "", "")
	require.NoError(t, err)
	r.clock.Advance(20 * day) // auto-approved at day 13, observed day 30
	st := statusesOf(t, r, "reg-b")
	assert.Empty(t, st) // transferPeriod ended day 18
	assert.Nil(t, r.domains["example.com"].Grace)

	r2 := graceReg(t, Options{TransferWindow: 3 * day})
	r2.clock.Advance(10 * day)
	_, err = xreq(r2, "reg-b", "pw-ex", "", "")
	require.NoError(t, err)
	r2.clock.Advance(4 * day) // approved at day 13, now day 14
	assert.Equal(t, []string{RGPTransferPeriod}, statusesOf(t, r2, "reg-b"))
	end := r2.domains["example.com"].Grace[0].End
	assert.Equal(t, r2.domains["example.com"].TrDate.Add(5*day), end)
}

func TestTransferLock(t *testing.T) {
	r := xferFixture(t, Options{TransferLock: 60 * day})
	r.clock.Advance(59 * day)
	_, err := xreq(r, "reg-b", "pw-ex", "", "")
	var e *Error
	require.ErrorAs(t, err, &e)
	assert.Equal(t, KindProhibited, e.Kind)
	assert.Equal(t, "domain is within 60 days of registration/transfer", e.Reason)
	r.clock.Advance(day)
	v, err := xreq(r, "reg-b", "pw-ex", "", "")
	require.NoError(t, err)
	_, err = r.TransferApprove("reg-a", "example.com")
	require.NoError(t, err)
	_ = v
	trDate := r.domains["example.com"].TrDate
	// new sponsor reg-b; second request inside 60d of trDate is locked
	pw := r.domains["example.com"].AuthInfo
	_, err = r.TransferRequest("reg-a", DomainTransferReq{Name: "example.com", AuthInfo: &pw})
	require.ErrorAs(t, err, &e)
	assert.Equal(t, KindProhibited, e.Kind)
	r.clock.Advance(60 * day)
	_, err = r.TransferRequest("reg-a", DomainTransferReq{Name: "example.com", AuthInfo: &pw})
	require.NoError(t, err)
	assert.False(t, trDate.IsZero())
	// approve/reject/query never blocked by the lock
	_, err = r.TransferQuery("reg-a", "example.com")
	require.NoError(t, err)
	_, err = r.TransferCancel("reg-a", "example.com")
	require.NoError(t, err)
}

func TestTransferLockZeroSkips(t *testing.T) {
	r := xferFixture(t, Options{})
	_, err := xreq(r, "reg-b", "pw-ex", "", "")
	require.NoError(t, err)
}

func TestDaysText(t *testing.T) {
	assert.Equal(t, "60 days", daysText(60*day))
	assert.Equal(t, "1 day", daysText(day))
	assert.Equal(t, "36h0m0s", daysText(36*time.Hour))
}

// TestGraceCrossProduct pins the state x operation table (PITFALLS #4).
func TestGraceCrossProduct(t *testing.T) {
	windows := []string{"", RGPAddPeriod, RGPRenewPeriod, RGPAutoRenewPeriod, RGPTransferPeriod}
	for _, w := range windows {
		t.Run("window="+w, func(t *testing.T) {
			setup := func() *Registry {
				r := graceReg(t, Options{})
				delete(r.hosts, "ns1.example.com")
				d := cloneDomain(r.domains["example.com"])
				d.Grace = nil
				if w != "" {
					r.openGrace(d, w, r.clock.Now())
				}
				r.unlinkDomain(r.domains["example.com"])
				r.domains["example.com"] = d
				r.linkDomain(d)
				return r
			}
			// delete
			r := setup()
			ex := r.domains["example.com"].ExDate
			pending, err := r.DeleteDomain("reg-a", "example.com")
			require.NoError(t, err)
			if w == RGPAddPeriod {
				assert.False(t, pending)
				assert.NotContains(t, r.domains, "example.com")
			} else {
				assert.True(t, pending)
				assert.Equal(t, ex, r.domains["example.com"].ExDate)
				assert.Nil(t, r.domains["example.com"].Grace)
				assert.Equal(t, RGPRedemptionPeriod, r.domains["example.com"].RGP.Status)
			}
			// renew allowed, opens renewPeriod, keeps others
			r = setup()
			require.NoError(t, renewNow(r))
			assert.Contains(t, statusesOf(t, r, "reg-a"), RGPRenewPeriod)
			if w != "" && w != RGPRenewPeriod {
				assert.Contains(t, statusesOf(t, r, "reg-a"), w)
			}
			// transfer request allowed (no lock), completion opens transferPeriod
			r = setup()
			_, err = xreq(r, "reg-b", "pw-ex", "", "")
			require.NoError(t, err)
			_, err = r.TransferApprove("reg-a", "example.com")
			require.NoError(t, err)
			assert.Contains(t, statusesOf(t, r, "reg-b"), RGPTransferPeriod)
			if w != "" && w != RGPTransferPeriod {
				assert.Contains(t, statusesOf(t, r, "reg-b"), w)
			}
			require.NoError(t, r.CheckInvariants())
			// restore on a non-pendingDelete domain -> 2304
			r = setup()
			_, err = r.RestoreRequest("reg-a", "example.com")
			var e *Error
			require.ErrorAs(t, err, &e)
			assert.Equal(t, KindProhibited, e.Kind)
		})
	}
}
