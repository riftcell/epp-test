//go:build unit

package store

import (
	"container/heap"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEventHeapOrdering(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	h := &eventHeap{}
	for _, e := range []event{
		{t0.Add(time.Hour), evTransferDue, "a.com"},
		{t0, evNonRGPPurge, "a.com"},
		{t0, evRGP, "b.com"},
		{t0, evRGP, "a.com"},
		{t0, evTransferDue, "z.com"},
		{t0, evExDate, "a.com"},
		{t0, evContactTransferDue, "a.com"},
	} {
		heap.Push(h, e)
	}
	var got []event
	for h.Len() > 0 {
		got = append(got, heap.Pop(h).(event))
	}
	want := []event{
		{t0, evTransferDue, "z.com"},
		{t0, evContactTransferDue, "a.com"},
		{t0, evExDate, "a.com"},
		{t0, evRGP, "a.com"},
		{t0, evRGP, "b.com"},
		{t0, evNonRGPPurge, "a.com"},
		{t0.Add(time.Hour), evTransferDue, "a.com"},
	}
	assert.Equal(t, want, got)
}

func TestExpireStaleEventsDropped(t *testing.T) {
	r := xferFixture(t, Options{TransferWindow: autoWin})
	_, err := xreq(r, "reg-b", "pw-ex", "", "")
	require.NoError(t, err)
	r.mu.Lock()
	h := r.collectDueLocked(r.clock.Now().Add(time.Hour))
	r.mu.Unlock()
	require.Equal(t, 1, h.Len())
	// Domain removed before the event is processed: expireLocked must not panic and must drop it.
	r.mu.Lock()
	delete(r.domains, "example.com")
	r.expireLocked(r.clock.Now().Add(time.Hour))
	r.mu.Unlock()
}

func mixedEvents(t *testing.T, step time.Duration) (*Registry, map[string]int) {
	t.Helper()
	r := rgpReg(t, Options{TransferWindow: autoWin, DeleteGrace: day})
	for _, n := range []string{"a.com", "b.com", "c.com", "d.com"} {
		mustDomain(t, r, "reg-a", n)
	}
	_, err := xreq(r, "reg-b", "pw-ex", "", "")
	_ = err
	_, err = r.DeleteDomain("reg-a", "c.com")
	require.NoError(t, err)
	end := r.clock.Now().Add(45 * day)
	for r.clock.Now().Before(end) {
		r.clock.Advance(step)
		if step == time.Hour || step == 45*day {
			r.mu.Lock()
			r.expireLocked(r.clock.Now())
			r.mu.Unlock()
		}
	}
	r.mu.Lock()
	r.expireLocked(r.clock.Now())
	r.mu.Unlock()
	out := map[string]int{}
	for n, d := range r.domains {
		out[n] = len(d.Statuses)
	}
	return r, out
}

func TestExpireMixedMatchesHourlySteps(t *testing.T) {
	r1, s1 := mixedEvents(t, 45*day)
	r2, s2 := mixedEvents(t, time.Hour)
	assert.Equal(t, s1, s2)
	assert.Equal(t, r1.nextMsg, r2.nextMsg)
	assert.NotContains(t, s1, "c.com")
	require.NoError(t, r1.CheckInvariants())
}
