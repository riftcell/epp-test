package fixture

import (
	"math"
	"sync"
)

// Counters holds per-fixture, per-scope-key match counts (D-03). The server keeps one for global/registrar scope
// (key "" or the clID) and one per connection for connection scope. mu is a leaf lock.
type Counters struct {
	mu sync.Mutex
	n  map[int]map[string]int
}

// NewCounters returns empty counters.
func NewCounters() *Counters {
	return &Counters{n: map[int]map[string]int{}}
}

// Reset zeroes every counter (D-17: same as a fresh process).
func (c *Counters) Reset() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.n = map[int]map[string]int{}
}

// ResetKey zeroes the counters of one scope key (a registrar login) and leaves every other key untouched.
func (c *Counters) ResetKey(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, m := range c.n {
		delete(m, key)
	}
}

// incLocked increments and returns the count for fixture i and key. The caller holds c.mu.
func (c *Counters) incLocked(i int, key string) int {
	if c.n == nil {
		c.n = map[int]map[string]int{}
	}
	m := c.n[i]
	if m == nil {
		m = map[string]int{}
		c.n[i] = m
	}
	if m[key] < math.MaxInt32 {
		m[key]++
	}
	return m[key]
}
