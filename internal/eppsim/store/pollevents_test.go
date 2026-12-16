//go:build unit

package store

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func queued(r *Registry, clID string) []Message { return append([]Message(nil), r.queues[clID]...) }

func TestPollEventsOffNoMessages(t *testing.T) {
	r := exReg(t, ExDateExpire, Options{RGP: true, Grace: true})
	n := r.nextMsg
	settle(r, 366*day)
	require.NoError(t, r.SetServerStatus("example.com", "serverHold"))
	settle(r, 100*day)
	assert.Equal(t, n, r.nextMsg)
	assert.Empty(t, r.queues)
}

func TestPollAutoRenew(t *testing.T) {
	r := exReg(t, ExDateAutoRenew, Options{PollEvents: PollAutoRenew})
	e := r.domains["example.com"].ExDate
	settle(r, 366*day)
	q := queued(r, "reg-a")
	require.Len(t, q, 1)
	assert.Equal(t, e, q[0].QDate)
	assert.Equal(t, "Domain example.com auto-renewed until "+AddMonths(e, 12).UTC().Format("2006-01-02")+".", q[0].Text)
}

func TestPollExpiryThenPurgeImmediate(t *testing.T) {
	r := exReg(t, ExDateExpire, Options{PollEvents: PollExpiry | PollPurge})
	e := r.domains["example.com"].ExDate
	settle(r, 366*day)
	q := queued(r, "reg-a")
	require.Len(t, q, 2)
	assert.Equal(t, "Domain example.com expired.", q[0].Text)
	assert.Nil(t, q[0].Pan)
	assert.Equal(t, "Domain example.com purged.", q[1].Text)
	require.NotNil(t, q[1].Pan)
	assert.True(t, q[1].Pan.Result)
	assert.Equal(t, e, q[0].QDate)
	assert.Equal(t, e, q[1].QDate)
}

func TestPollPurgeRGPAndNonRGP(t *testing.T) {
	r := exReg(t, ExDateOff, Options{RGP: true, PollEvents: PollPurge})
	require.NoError(t, r.DeleteHost("reg-a", "ns1.example.com"))
	_, err := r.DeleteDomain("reg-a", "example.com")
	require.NoError(t, err)
	del := r.clock.Now()
	settle(r, 100*day)
	q := queued(r, "reg-a")
	require.Len(t, q, 1)
	want := del.Add(r.rgpRedemption + r.rgpPendingDelete)
	assert.Equal(t, want, q[0].QDate)
	assert.Equal(t, want, q[0].Pan.Date)

	n := exReg(t, ExDateOff, Options{DeleteGrace: 3 * day, PollEvents: PollPurge})
	require.NoError(t, n.DeleteHost("reg-a", "ns1.example.com"))
	_, err = n.DeleteDomain("reg-a", "example.com")
	require.NoError(t, err)
	del = n.clock.Now()
	settle(n, 10*day)
	q = queued(n, "reg-a")
	require.Len(t, q, 1)
	assert.Equal(t, del.Add(3*day), q[0].Pan.Date)
}

func TestPollRestoreSuccessAndLapse(t *testing.T) {
	r := exReg(t, ExDateOff, Options{RGP: true, PollEvents: PollRestore})
	require.NoError(t, r.DeleteHost("reg-a", "ns1.example.com"))
	_, err := r.DeleteDomain("reg-a", "example.com")
	require.NoError(t, err)
	_, err = r.RestoreRequest("reg-a", "example.com")
	require.NoError(t, err)
	r.clock.Advance(time.Hour)
	_, err = r.RestoreReport("reg-a", "example.com")
	require.NoError(t, err)
	q := queued(r, "reg-a")
	require.Len(t, q, 1)
	assert.True(t, q[0].Pan.Result)
	assert.Equal(t, r.clock.Now(), q[0].Pan.Date)

	l := exReg(t, ExDateOff, Options{RGP: true, PollEvents: PollRestore})
	require.NoError(t, l.DeleteHost("reg-a", "ns1.example.com"))
	_, err = l.DeleteDomain("reg-a", "example.com")
	require.NoError(t, err)
	_, err = l.RestoreRequest("reg-a", "example.com")
	require.NoError(t, err)
	res := l.clock.Now()
	settle(l, 30*day)
	q = queued(l, "reg-a")
	require.Len(t, q, 1)
	assert.False(t, q[0].Pan.Result)
	assert.Equal(t, res.Add(l.rgpPendingRestore), q[0].Pan.Date)
}

func TestPollStatusServerOnly(t *testing.T) {
	r := exReg(t, ExDateOff, Options{PollEvents: PollStatus})
	require.NoError(t, r.SetServerStatus("example.com", "serverHold"))
	require.NoError(t, r.ClearServerStatus("example.com", "serverHold"))
	q := queued(r, "reg-a")
	require.Len(t, q, 2)
	assert.Equal(t, "Status serverHold added.", q[0].Text)
	assert.Equal(t, "Status serverHold removed.", q[1].Text)
}

func TestPollQueueFullDropsNewestStateUnchanged(t *testing.T) {
	a := exReg(t, ExDateAutoRenew, Options{PollEvents: PollAutoRenew})
	b := exReg(t, ExDateAutoRenew, Options{PollEvents: PollAutoRenew, MaxQueue: 1})
	settle(a, 1200*day)
	settle(b, 1200*day)
	assert.Len(t, queued(a, "reg-a"), 3)
	assert.Len(t, queued(b, "reg-a"), 1)
	assert.Equal(t, a.domains["example.com"].ExDate, b.domains["example.com"].ExDate)
}
