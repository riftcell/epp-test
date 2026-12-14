//go:build unit

package store

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const day = 24 * time.Hour

func rgpReg(t *testing.T, o Options) *Registry {
	t.Helper()
	o.RGP = true
	return newReg(t, o)
}

func rgpInfo(t *testing.T, r *Registry, name string) DomainView {
	t.Helper()
	v, _, err := r.InfoDomain("reg-a", name, nil, "")
	require.NoError(t, err)
	return v
}

func rgpDeleted(t *testing.T, r *Registry) time.Time {
	t.Helper()
	mustDomain(t, r, "reg-a", "example.com")
	pending, err := r.DeleteDomain("reg-a", "example.com")
	require.NoError(t, err)
	require.True(t, pending)
	return r.clock.Now()
}

func TestRGPDefaults(t *testing.T) {
	r := rgpReg(t, Options{})
	assert.True(t, r.RGPEnabled())
	assert.Equal(t, DefaultRGPRedemption, r.rgpRedemption)
	assert.Equal(t, DefaultRGPPendingDelete, r.rgpPendingDelete)
	assert.Equal(t, DefaultRGPPendingRestore, r.rgpPendingRestore)
	assert.Equal(t, 720*time.Hour, DefaultRGPRedemption)
	assert.False(t, newReg(t, Options{}).RGPEnabled())
}

func TestRGPDeleteEntersRedemption(t *testing.T) {
	for _, grace := range []time.Duration{0, 24 * time.Hour} {
		r := rgpReg(t, Options{DeleteGrace: grace})
		t0 := rgpDeleted(t, r)
		v := rgpInfo(t, r, "example.com")
		assert.Contains(t, v.Statuses, "pendingDelete")
		assert.NotContains(t, v.Statuses, "ok")
		assert.Equal(t, RGPRedemptionPeriod, v.RGPStatus)
		assert.Equal(t, t0, r.domains["example.com"].DeleteAt)
		require.NoError(t, r.CheckInvariants())
	}
}

func TestRGPOffUnchanged(t *testing.T) {
	r := newReg(t, Options{DeleteGrace: 24 * time.Hour})
	mustDomain(t, r, "reg-a", "example.com")
	pending, err := r.DeleteDomain("reg-a", "example.com")
	require.NoError(t, err)
	assert.True(t, pending)
	assert.Equal(t, "", rgpInfo(t, r, "example.com").RGPStatus)
}

func TestRestoreFlow(t *testing.T) {
	r := rgpReg(t, Options{})
	rgpDeleted(t, r)
	before := rgpInfo(t, r, "example.com")
	r.clock.Advance(day)

	v, err := r.RestoreRequest("reg-a", "example.com")
	require.NoError(t, err)
	assert.Equal(t, RGPPendingRestore, v.RGPStatus)
	assert.Equal(t, r.clock.Now(), v.UpDate)
	_, err = r.RestoreRequest("reg-a", "example.com")
	e := storeErr(t, err)
	assert.Equal(t, KindProhibited, e.Kind)
	assert.Equal(t, RGPPendingRestore, e.Value)

	v, err = r.RestoreReport("reg-a", "example.com")
	require.NoError(t, err)
	assert.Equal(t, "", v.RGPStatus)
	assert.NotContains(t, v.Statuses, "pendingDelete")
	assert.Equal(t, before.ExDate, v.ExDate)
	assert.Equal(t, before.AuthInfo, v.AuthInfo)
	assert.Equal(t, before.Registrant, v.Registrant)
	assert.Equal(t, "reg-a", v.UpID)
	assert.Nil(t, r.domains["example.com"].RGP)
	assert.True(t, r.domains["example.com"].DeleteAt.IsZero())
	require.NoError(t, r.CheckInvariants())
	res := r.CheckDomains([]string{"example.com"})
	require.Len(t, res, 1)
	assert.False(t, res[0].Avail)
}

func TestRestoreExDateInPastUnchanged(t *testing.T) {
	r := rgpReg(t, Options{})
	mustDomain(t, r, "reg-a", "example.com")
	ex := rgpInfo(t, r, "example.com").ExDate
	r.clock.Advance(3 * 365 * day) // exDate is now in the past; no auto-expiry (Phase 10 D-05)
	_, err := r.DeleteDomain("reg-a", "example.com")
	require.NoError(t, err)
	_, err = r.RestoreRequest("reg-a", "example.com")
	require.NoError(t, err)
	v, err := r.RestoreReport("reg-a", "example.com")
	require.NoError(t, err)
	assert.Equal(t, ex, v.ExDate)
	assert.True(t, v.ExDate.Before(r.clock.Now()))
}

func TestRestoreErrors(t *testing.T) {
	r := rgpReg(t, Options{})
	mustDomain(t, r, "reg-a", "example.com")
	_, err := r.RestoreRequest("reg-a", "example.com")
	e := storeErr(t, err)
	assert.Equal(t, KindProhibited, e.Kind)
	assert.Contains(t, e.Reason, "not in redemptionPeriod")

	_, err = r.DeleteDomain("reg-a", "example.com")
	require.NoError(t, err)
	_, err = r.RestoreReport("reg-a", "example.com")
	e = storeErr(t, err)
	assert.Equal(t, KindProhibited, e.Kind)
	assert.Equal(t, RGPRedemptionPeriod, e.Value)
	assert.Contains(t, e.Reason, "not in pendingRestore")

	_, err = r.RestoreRequest("reg-b", "example.com")
	assert.Equal(t, KindNotSponsor, storeErr(t, err).Kind)
	_, err = r.RestoreReport("reg-b", "example.com")
	assert.Equal(t, KindNotSponsor, storeErr(t, err).Kind)
	_, err = r.RestoreRequest("reg-a", "nope.com")
	assert.Equal(t, KindNotFound, storeErr(t, err).Kind)

	off := newReg(t, Options{})
	_, err = off.RestoreRequest("reg-a", "example.com")
	e = storeErr(t, err)
	assert.Equal(t, KindUnimplemented, e.Kind)
	assert.Equal(t, "rgp:restore", e.Value)
}

func TestRestoreIgnoresUpdateProhibited(t *testing.T) {
	r := rgpReg(t, Options{})
	mustDomain(t, r, "reg-a", "example.com")
	require.NoError(t, r.SetServerStatus("example.com", "serverUpdateProhibited"))
	_, err := r.DeleteDomain("reg-a", "example.com")
	require.NoError(t, err)
	_, err = r.RestoreRequest("reg-a", "example.com")
	require.NoError(t, err)
}

func TestRGPGatesOtherCommands(t *testing.T) {
	r := rgpReg(t, Options{})
	rgpDeleted(t, r)
	_, err := r.UpdateDomain("reg-a", DomainUpdate{Name: "example.com", AddStatus: []string{"clientHold"}})
	assert.Equal(t, KindProhibited, storeErr(t, err).Kind)
	_, err = r.DeleteDomain("reg-a", "example.com")
	assert.Equal(t, KindProhibited, storeErr(t, err).Kind)
	_, err = renew(r, "2027-01-15", "1", "y")
	assert.Equal(t, KindProhibited, storeErr(t, err).Kind)
}

func rgpExists(r *Registry, name string) bool {
	_, _, err := r.InfoDomain("reg-a", name, nil, "")
	return err == nil
}

func TestRGPLifecyclePurge(t *testing.T) {
	r := rgpReg(t, Options{})
	t0 := rgpDeleted(t, r)
	assert.Equal(t, t0.Add(30*day), r.nextPurge)

	r.clock.Advance(30*day - time.Second)
	assert.Equal(t, RGPRedemptionPeriod, rgpInfo(t, r, "example.com").RGPStatus)
	require.NoError(t, r.CheckInvariants())

	r.clock.Advance(time.Second)
	assert.Equal(t, RGPPendingDelete, rgpInfo(t, r, "example.com").RGPStatus)
	assert.Equal(t, t0.Add(30*day), r.domains["example.com"].RGP.PDStart)
	require.NoError(t, r.CheckInvariants())

	// restore is no longer possible in the pendingDelete sub-state
	_, err := r.RestoreRequest("reg-a", "example.com")
	assert.Equal(t, KindProhibited, storeErr(t, err).Kind)

	r.clock.Advance(5*day - time.Second)
	assert.True(t, rgpExists(r, "example.com"))
	r.clock.Advance(time.Second)
	_, _, err = r.InfoDomain("reg-a", "example.com", nil, "")
	assert.Equal(t, KindNotFound, storeErr(t, err).Kind)
	require.NoError(t, r.CheckInvariants())
	assert.True(t, r.nextPurge.IsZero())
	assert.Empty(t, r.contactRefs["regc1"])
}

func TestRGPSingleBigAdvance(t *testing.T) {
	r := rgpReg(t, Options{})
	rgpDeleted(t, r)
	r.clock.Advance(40 * day)
	assert.False(t, rgpExists(r, "example.com"))
	require.NoError(t, r.CheckInvariants())
}

func TestRGPPendingRestoreLapse(t *testing.T) {
	r := rgpReg(t, Options{})
	t0 := rgpDeleted(t, r)
	r.clock.Advance(10 * day)
	_, err := r.RestoreRequest("reg-a", "example.com")
	require.NoError(t, err)
	assert.Equal(t, t0.Add(17*day), r.nextPurge)
	r.clock.Advance(7 * day)
	v := rgpInfo(t, r, "example.com")
	assert.Equal(t, RGPRedemptionPeriod, v.RGPStatus)
	assert.True(t, r.domains["example.com"].RGP.ResTime.IsZero())
	require.NoError(t, r.CheckInvariants())
	assert.Equal(t, t0.Add(30*day), r.nextPurge) // redemption clock continues from the delete time
	r.clock.Advance(13*day - time.Second)
	assert.Equal(t, RGPRedemptionPeriod, rgpInfo(t, r, "example.com").RGPStatus)
	r.clock.Advance(time.Second)
	assert.Equal(t, RGPPendingDelete, rgpInfo(t, r, "example.com").RGPStatus)
	r.clock.Advance(5 * day)
	assert.False(t, rgpExists(r, "example.com"))
}

func TestRGPLapseAfterRedemptionEnd(t *testing.T) {
	r := rgpReg(t, Options{})
	t0 := rgpDeleted(t, r)
	r.clock.Advance(28 * day)
	_, err := r.RestoreRequest("reg-a", "example.com")
	require.NoError(t, err)
	// one advance across lapse (T0+35d), redEnd (T0+30d) and the pendingDelete end (T0+40d)
	r.clock.Advance(12*day - time.Second) // T0+40d-1s
	v := rgpInfo(t, r, "example.com")
	assert.Equal(t, RGPPendingDelete, v.RGPStatus)
	assert.Equal(t, t0.Add(35*day), r.domains["example.com"].RGP.PDStart)
	require.NoError(t, r.CheckInvariants())
	r.clock.Advance(time.Second)
	assert.False(t, rgpExists(r, "example.com"))
}

func TestRGPRestoredSurvives(t *testing.T) {
	r := rgpReg(t, Options{})
	rgpDeleted(t, r)
	r.clock.Advance(10 * day)
	_, err := r.RestoreRequest("reg-a", "example.com")
	require.NoError(t, err)
	r.clock.Advance(2 * day)
	_, err = r.RestoreReport("reg-a", "example.com")
	require.NoError(t, err)
	assert.True(t, r.nextPurge.IsZero())
	r.clock.Advance(60 * day)
	assert.True(t, rgpExists(r, "example.com"))
	require.NoError(t, r.CheckInvariants())
}

func TestRGPOffDeleteGraceUnchanged(t *testing.T) {
	r := newReg(t, Options{DeleteGrace: 24 * time.Hour})
	mustDomain(t, r, "reg-a", "example.com")
	_, err := r.DeleteDomain("reg-a", "example.com")
	require.NoError(t, err)
	r.clock.Advance(24 * time.Hour)
	assert.False(t, rgpExists(r, "example.com"))
}
