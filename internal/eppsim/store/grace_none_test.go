//go:build unit

package store

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGraceNoneRenewOpensNoWindow(t *testing.T) {
	r := graceReg(t, Options{RenewGrace: DurationNone})
	assert.Equal(t, []string{RGPAddPeriod}, statusesOf(t, r, "reg-a"))
	r.clock.Advance(day)
	require.NoError(t, renewNow(r))
	assert.Equal(t, []string{RGPAddPeriod}, statusesOf(t, r, "reg-a"))
	require.NoError(t, r.CheckInvariants())
}

func TestGraceZeroAddKeepsIcannDefault(t *testing.T) {
	r := graceReg(t, Options{AddGrace: 0})
	assert.Equal(t, 5*day, r.addGrace)
	assert.Equal(t, []string{RGPAddPeriod}, statusesOf(t, r, "reg-a"))
}

func TestGraceNoneAddOpensNoWindow(t *testing.T) {
	r := graceReg(t, Options{AddGrace: DurationNone})
	assert.Empty(t, statusesOf(t, r, "reg-a"))
}

func TestRGPNonePendingDeletePurgesAtOnce(t *testing.T) {
	r := rgpReg(t, Options{RGPPendingDelete: DurationNone})
	rgpDeleted(t, r)
	r.clock.Advance(30 * day)
	assert.False(t, rgpExists(r, "example.com"))
	require.NoError(t, r.CheckInvariants())
}

func TestTransferLockAndDeleteGraceNoneAreOff(t *testing.T) {
	r := xferFixture(t, Options{TransferLock: DurationNone, DeleteGrace: DurationNone})
	assert.Equal(t, int64(0), int64(r.transferLock))
	assert.Equal(t, int64(0), int64(r.deleteGrace))
}
