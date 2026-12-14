//go:build unit

package simtime

import (
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestClock(t *testing.T) {
	start, err := time.Parse(time.RFC3339, "2026-01-15T10:00:00.7Z")
	require.NoError(t, err)
	c := New(start)
	first := c.Now()
	assert.Equal(t, 0, first.Nanosecond())
	assert.Equal(t, first, c.Now())

	c.Advance(48 * time.Hour)
	assert.Equal(t, first.Add(48*time.Hour), c.Now())

	t2, err := time.Parse(time.RFC3339, "2027-03-01T00:00:00+02:00")
	require.NoError(t, err)
	c.Set(t2)
	assert.Equal(t, t2.UTC(), c.Now())
	assert.Equal(t, time.UTC, c.Now().Location())
}

type fakeReal struct {
	mu sync.Mutex
	t  time.Time
}

func (f *fakeReal) now() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.t
}

func (f *fakeReal) move(d time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.t = f.t.Add(d)
}

func TestRunningClock(t *testing.T) {
	start := time.Date(2026, 1, 15, 10, 0, 0, 700_000_000, time.UTC)
	base := start.Truncate(time.Second)
	f := &fakeReal{t: time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)}
	c := NewRunning(start, f.now)
	assert.True(t, c.Running())
	assert.False(t, New(start).Running())
	assert.Equal(t, base, c.Now())
	f.move(1500 * time.Millisecond)
	assert.Equal(t, base.Add(time.Second), c.Now())
	f.move(13500 * time.Millisecond)
	assert.Equal(t, base.Add(15*time.Second), c.Now())

	c.Advance(time.Hour)
	f.move(2 * time.Second)
	assert.Equal(t, base.Add(time.Hour+17*time.Second), c.Now())

	set := time.Date(2027, 5, 5, 5, 5, 5, 0, time.UTC)
	c.Set(set)
	assert.Equal(t, set, c.Now())
	f.move(3 * time.Second)
	assert.Equal(t, set.Add(3*time.Second), c.Now())
}

func TestRunningClockRealTime(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	c := NewRunning(start, nil)
	assert.False(t, c.Now().Before(start))
}

func TestClockConcurrent(t *testing.T) {
	f := &fakeReal{t: time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)}
	c := NewRunning(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), f.now)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				c.Advance(time.Second)
				_ = c.Now()
				f.move(time.Millisecond)
			}
		}()
	}
	wg.Wait()
	assert.False(t, c.Now().IsZero())
}
