package index

import (
	"sync/atomic"
	"time"
)

// RouteTable is an immutable routing snapshot. A query reads exactly one
// published table and therefore hits exactly one index version.
type RouteTable struct {
	ActiveVersion  Version            `json:"activeVersion"`
	ActiveIndex    string             `json:"activeIndex"`
	Phase          string             `json:"phase"`
	Routes         map[string]Version `json:"routes"`
	UpdatedAt      time.Time          `json:"updatedAt"`
	CutoverAt      *time.Time         `json:"cutoverAt,omitempty"`
	WindowDeadline *time.Time         `json:"windowDeadline,omitempty"`
}

// Router publishes route tables atomically.
type Router struct {
	current atomic.Pointer[RouteTable]
}

// NewRouter creates a router with the initial table.
func NewRouter(initial RouteTable) *Router {
	r := &Router{}
	table := initial
	r.current.Store(&table)
	return r
}

// Current returns the published table.
func (r *Router) Current() RouteTable {
	return *r.current.Load()
}

// Publish atomically replaces the routing table.
func (r *Router) Publish(table RouteTable) {
	t := table
	r.current.Store(&t)
}

// ActiveVersion returns the single active version.
func (r *Router) ActiveVersion() Version {
	return r.Current().ActiveVersion
}
