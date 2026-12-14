// Package simtime provides the simulator's virtual clock: frozen (default, D-06) or running (D-01).
package simtime

import (
	"sync"
	"time"
)

// Clock is a virtual clock. Frozen clocks move only via Advance or Set; running
// clocks additionally follow real time from an injectable source.
type Clock struct {
	mu      sync.Mutex
	now     time.Time        // frozen instant, or the running base
	running bool             // true when following nowFn
	origin  time.Time        // nowFn() when the running base was last set
	nowFn   func() time.Time // real-time source for running mode
}

// New returns a clock frozen at start (UTC, truncated to seconds).
func New(start time.Time) *Clock {
	return &Clock{now: start.UTC().Truncate(time.Second)}
}

// NewRunning returns a clock that starts at start and follows real time from
// nowFn (nil means time.Now).
func NewRunning(start time.Time, nowFn func() time.Time) *Clock {
	if nowFn == nil {
		nowFn = time.Now
	}
	return &Clock{now: start.UTC().Truncate(time.Second), running: true, origin: nowFn(), nowFn: nowFn}
}

// Running reports whether the clock follows real time.
func (c *Clock) Running() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.running
}

// Now returns the current virtual instant.
func (c *Clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.running {
		return c.now.Add(c.nowFn().Sub(c.origin)).UTC().Truncate(time.Second)
	}
	return c.now
}

// Advance moves the clock forward by d (an offset when running).
func (c *Clock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

// Set replaces the current instant; a running clock restarts from t.
func (c *Clock) Set(t time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = t.UTC().Truncate(time.Second)
	if c.running {
		c.origin = c.nowFn()
	}
}
