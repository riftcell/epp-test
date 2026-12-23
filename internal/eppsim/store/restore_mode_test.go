//go:build unit

package store

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseRestoreMode(t *testing.T) {
	for in, want := range map[string]RestoreMode{"": RestoreModeReport, "report": RestoreModeReport, "request": RestoreModeRequest} {
		got, err := ParseRestoreMode(in)
		require.NoError(t, err, in)
		assert.Equal(t, want, got, in)
	}
	_, err := ParseRestoreMode("x")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "report or request")
}

func TestRestoreModeReportUnchanged(t *testing.T) {
	r := rgpReg(t, Options{RestoreMode: RestoreModeReport})
	rgpDeleted(t, r)
	v, err := r.RestoreRequest("reg-a", "example.com")
	require.NoError(t, err)
	assert.Equal(t, RGPPendingRestore, v.RGPStatus)
	assert.Equal(t, RestoreModeReport, r.RestoreMode())
}

func TestRestoreModeRequestRestoresAtOnce(t *testing.T) {
	for _, ev := range []PollEvents{PollRestore, 0} {
		r := rgpReg(t, Options{RestoreMode: RestoreModeRequest, PollEvents: ev, ExDateMode: ExDateExpire})
		rgpDeleted(t, r)
		r.clock.Advance(day)
		v, err := r.RestoreRequest("reg-a", "example.com")
		require.NoError(t, err)
		assert.Equal(t, "", v.RGPStatus)
		assert.NotContains(t, v.Statuses, "pendingDelete")
		d := r.domains["example.com"]
		assert.Nil(t, d.RGP)
		assert.True(t, d.DeleteAt.IsZero())
		assert.False(t, d.serverDelete)
		assert.True(t, d.ExDate.After(r.clock.Now()))
		if ev == PollRestore {
			q := queued(r, "reg-a")
			require.Len(t, q, 1)
			assert.True(t, q[0].Pan.Result)
		} else {
			assert.Empty(t, queued(r, "reg-a"))
		}
		require.NoError(t, r.CheckInvariants())

		_, err = r.RestoreReport("reg-a", "example.com")
		assert.Equal(t, KindProhibited, storeErr(t, err).Kind)
	}
}
