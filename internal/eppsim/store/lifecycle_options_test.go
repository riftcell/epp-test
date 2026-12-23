//go:build unit

package store

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParsePollEvents(t *testing.T) {
	p, err := ParsePollEvents("")
	require.NoError(t, err)
	assert.Equal(t, PollEvents(0), p)

	p, err = ParsePollEvents("purge,expiry")
	require.NoError(t, err)
	assert.Equal(t, PollPurge|PollExpiry, p)

	p, err = ParsePollEvents("all")
	require.NoError(t, err)
	assert.Equal(t, PollAll, p)

	p, err = ParsePollEvents(" status , restore ")
	require.NoError(t, err)
	assert.Equal(t, PollStatus|PollRestore, p)

	_, err = ParsePollEvents("bogus")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unknown poll event class")
	assert.Contains(t, err.Error(), "bogus")

	assert.False(t, PollEvents(0).Has(PollPurge))
	assert.True(t, PollAll.Has(PollStatus))
}

func TestParseExDateMode(t *testing.T) {
	for in, want := range map[string]ExDateMode{"": ExDateOff, "off": ExDateOff, "autorenew": ExDateAutoRenew, "expire": ExDateExpire} {
		m, err := ParseExDateMode(in)
		require.NoError(t, err)
		assert.Equal(t, want, m)
	}
	_, err := ParseExDateMode("weekly")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unknown exdate mode")
}

func TestLifecycleOptionsResolve(t *testing.T) {
	r := New(Options{})
	assert.False(t, r.GraceEnabled())
	assert.False(t, r.ContactTransferEnabled())
	assert.False(t, r.lifecycleActive())
	assert.Equal(t, ExDateOff, r.exMode)

	r = New(Options{Grace: true, AutoRenewGrace: time.Hour, ExDateMode: ExDateExpire, ContactTransfer: true})
	assert.True(t, r.GraceEnabled())
	assert.True(t, r.ContactTransferEnabled())
	assert.True(t, r.lifecycleActive())
	assert.Equal(t, DefaultAddGrace, r.addGrace)
	assert.Equal(t, time.Hour, r.autoRenewGrace)
}

func TestLifecycleActiveTriggers(t *testing.T) {
	for name, tc := range map[string]struct {
		opts Options
		want bool
	}{
		"none":            {Options{}, false},
		"transfer window": {Options{TransferWindow: 15 * time.Second}, true},
		"rgp":             {Options{RGP: true}, true},
		"delete grace":    {Options{DeleteGrace: time.Hour}, true},
		"window zero, rgp off, delete grace zero": {Options{TransferWindow: 0, RGP: false, DeleteGrace: 0}, false},
	} {
		t.Run(name, func(t *testing.T) {
			r := New(tc.opts)
			r.mu.RLock()
			defer r.mu.RUnlock()
			assert.Equal(t, tc.want, r.lifecycleActive())
		})
	}
}

func TestSettleAppliesTransferWindowOnly(t *testing.T) {
	r := xferFixture(t, Options{TransferWindow: autoWin})
	_, err := xreq(r, "reg-b", "pw-ex", "", "")
	require.NoError(t, err)
	r.clock.Advance(autoWin)
	r.Settle()
	r.mu.RLock()
	d := r.domains["example.com"]
	r.mu.RUnlock()
	require.NotNil(t, d)
	assert.Equal(t, "reg-b", d.ClID)
}
