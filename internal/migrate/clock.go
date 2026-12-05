package migrate

import (
	"sync"
	"time"
)

// Clock is either wall-clock (HTTP service) or a fixed virtual clock used by
// the reproducible one-shot simulation.
type Clock struct {
	mu      sync.Mutex
	t       time.Time
	virtual bool
}

// NewWallClock returns a clock backed by time.Now (UTC).
func NewWallClock() *Clock {
	return &Clock{t: time.Now().UTC(), virtual: false}
}

// NewVirtualClock returns a clock starting at start that only advances via
// Advance, making scenario timelines deterministic.
func NewVirtualClock(start time.Time) *Clock {
	return &Clock{t: start.UTC(), virtual: true}
}

// Now returns the current clock time.
func (c *Clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.virtual {
		return time.Now().UTC()
	}
	return c.t
}

// Advance moves a virtual clock forward. Wall clocks ignore advances.
func (c *Clock) Advance(d time.Duration) {
	if !c.virtual {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

// Virtual reports whether this is a fixed virtual clock.
func (c *Clock) Virtual() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.virtual
}
