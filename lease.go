package main

import (
	"fmt"
	"sort"
	"time"
)

type LeaseManager struct {
	leases  []Lease
	counter int
	now     func() time.Time
}

func NewLeaseManager(now func() time.Time) *LeaseManager {
	return &LeaseManager{now: now}
}

func (m *LeaseManager) Acquire(resource, holder string, ttl time.Duration) (Lease, error) {
	now := m.now()
	for _, l := range m.leases {
		if l.Resource == resource && !l.Released && now.Before(l.ExpiresAt) {
			return Lease{}, fmt.Errorf("resource %q already leased by %q", resource, l.Holder)
		}
	}
	m.counter++
	lease := Lease{
		ID:         fmt.Sprintf("lease-%s-%d", slug(resource), m.counter),
		Resource:   resource,
		Holder:     holder,
		AcquiredAt: now,
		ExpiresAt:  now.Add(ttl),
	}
	m.leases = append(m.leases, lease)
	return lease, nil
}

func (m *LeaseManager) Release(id string) {
	for i := range m.leases {
		if m.leases[i].ID == id {
			m.leases[i].Released = true
		}
	}
}

func (m *LeaseManager) List() []Lease {
	out := make([]Lease, len(m.leases))
	copy(out, m.leases)
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func slug(s string) string {
	out := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'a' && c <= 'z' || c >= '0' && c <= '9' {
			out = append(out, c)
		} else {
			out = append(out, '-')
		}
	}
	return string(out)
}
