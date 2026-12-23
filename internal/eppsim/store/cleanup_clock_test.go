//go:build unit

package store

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func clockFixture(t *testing.T, interval time.Duration) *Registry {
	t.Helper()
	r := newReg(t, Options{ContactCleanupInterval: interval, PollEvents: PollContactCleanup})
	mustRegistrant(t, r, "free1")
	return r
}

func TestCleanupClockBoundaries(t *testing.T) {
	r := clockFixture(t, 24*time.Hour)
	settle(r, 23*time.Hour)
	assert.Contains(t, r.contacts, "free1")
	settle(r, 2*time.Hour)
	assert.NotContains(t, r.contacts, "free1")
	q := queued(r, "reg-a")
	require.Len(t, q, 1)
	assert.Equal(t, r.cleanupAnchor.Add(24*time.Hour), q[0].QDate)

	mustRegistrant(t, r, "free2")
	settle(r, 100*time.Hour) // several boundaries, one pass
	assert.NotContains(t, r.contacts, "free2")
	assert.Len(t, queued(r, "reg-a"), 2)
	assert.Equal(t, r.cleanupAnchor.Add(5*24*time.Hour), queued(r, "reg-a")[1].QDate)
}

func TestCleanupClockOff(t *testing.T) {
	r := clockFixture(t, 0)
	assert.Zero(t, r.cleanupInterval)
	settle(r, 1000*time.Hour)
	assert.Contains(t, r.contacts, "free1")
	r = newReg(t, Options{})
	assert.False(t, r.lifecycleActive())
	r = newReg(t, Options{ContactCleanupInterval: DurationNone})
	assert.False(t, r.lifecycleActive())
}

func TestCleanupClockRewind(t *testing.T) {
	r := clockFixture(t, 24*time.Hour)
	settle(r, 25*time.Hour)
	assert.Equal(t, int64(1), r.lastCleanupIdx)
	settle(r, -30*time.Hour)
	assert.Equal(t, int64(-1), r.lastCleanupIdx)
	mustRegistrant(t, r, "free2")
	settle(r, 30*time.Hour)
	assert.NotContains(t, r.contacts, "free2")
}

func TestCleanupClockNoRetroactive(t *testing.T) {
	r := newReg(t, Options{})
	r.clock.Advance(500 * time.Hour)
	o := Options{Clock: r.clock, ContactCleanupInterval: 24 * time.Hour, CleanupAnchor: r.clock.Now().Add(-500 * time.Hour)}
	r2 := New(o)
	mustRegistrant(t, r2, "free1")
	r2.Settle()
	assert.Contains(t, r2.contacts, "free1")
	require.NoError(t, r2.Reset(o, Snapshot{}))
	assert.Equal(t, int64(20), r2.lastCleanupIdx)
}

func TestCleanupClockAfterDueEvents(t *testing.T) {
	r := newReg(t, Options{ContactCleanupInterval: 24 * time.Hour, DeleteGrace: time.Hour})
	mustRegistrant(t, r, "held")
	_, err := r.CreateDomain("reg-a", DomainCreate{Name: "example.com", Registrant: "held"})
	require.NoError(t, err)
	_, err = r.DeleteDomain("reg-a", "example.com")
	require.NoError(t, err)
	settle(r, 25*time.Hour)
	assert.NotContains(t, r.domains, "example.com")
	assert.NotContains(t, r.contacts, "held")
}
