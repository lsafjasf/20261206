// Package model tracks serving-model versions. Old versions are retained so
// historical service responses and rollback decisions stay auditable.
package model

import (
	"errors"
	"fmt"
	"sync"
	"time"
)

var ErrNotFound = errors.New("model version not found")

// Version describes one released serving model.
type Version struct {
	Name        string    `json:"name"`
	ReleasedAt  time.Time `json:"released_at"`
	Deprecated  bool      `json:"deprecated"`
	Description string    `json:"description"`
}

// Registry is a concurrency-safe catalog of model versions.
type Registry struct {
	mu       sync.RWMutex
	versions []Version
	active   string
	clock    func() time.Time
}

func NewRegistry(clock func() time.Time) *Registry {
	if clock == nil {
		clock = time.Now
	}
	r := &Registry{clock: clock}
	// Seed with two historical versions so old-version rollback is real.
	r.versions = []Version{
		{Name: "sentinel-v1", ReleasedAt: clock().Add(-720 * time.Hour), Deprecated: true, Description: "initial fingerprinting model"},
		{Name: "sentinel-v2", ReleasedAt: clock().Add(-360 * time.Hour), Deprecated: false, Description: "SimHash + shingle overlap"},
	}
	r.active = "sentinel-v2"
	return r
}

func (r *Registry) Release(name, description string) (Version, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, v := range r.versions {
		if v.Name == name {
			return Version{}, fmt.Errorf("model %q already exists", name)
		}
	}
	v := Version{Name: name, ReleasedAt: r.clock(), Description: description}
	r.versions = append(r.versions, v)
	r.active = name
	return v, nil
}

func (r *Registry) Rollback(name string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, v := range r.versions {
		if v.Name == name {
			r.active = name
			return nil
		}
	}
	return ErrNotFound
}

func (r *Registry) Active() Version {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, v := range r.versions {
		if v.Name == r.active {
			return v
		}
	}
	return Version{}
}

func (r *Registry) List() []Version {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Version, len(r.versions))
	copy(out, r.versions)
	return out
}
