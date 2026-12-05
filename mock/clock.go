// Package mock 提供可控假时钟与模拟 worker，用于复现假活跃、重复心跳与迟到回写。
package mock

import (
	"sync"
	"time"
)

// FakeClock 是可手动推进的时钟，实现 coordinator.Clock。
type FakeClock struct {
	mu  sync.Mutex
	now time.Time
}

// NewFakeClock 从给定起点创建假时钟。
func NewFakeClock(start time.Time) *FakeClock {
	return &FakeClock{now: start}
}

// Now 返回假当前时间。
func (c *FakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

// Advance 把时钟向前推进 d。
func (c *FakeClock) Advance(d time.Duration) time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
	return c.now
}

// Set 直接设置当前时间。
func (c *FakeClock) Set(t time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = t
}
