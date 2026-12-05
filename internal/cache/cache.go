// Package cache stores provenance envelopes on disk and evicts the least
// recently used entries when the configured capacity is exceeded.
package cache

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"tooltrace/internal/provenance"
)

// EvictionHook receives each removed entry so lineage state can be updated.
type EvictionHook func(envelope provenance.Envelope, reason string)

// Cache is a directory-backed envelope cache with in-memory LRU ordering.
type Cache struct {
	mu       sync.Mutex
	dir      string
	maxItems int
	order    []string
	index    map[string]provenance.Envelope
	keys     map[string]string
	onEvict  EvictionHook
}

func New(dir string, maxItems int, onEvict EvictionHook) (*Cache, error) {
	if maxItems < 1 {
		return nil, fmt.Errorf("cache maxItems must be >= 1, got %d", maxItems)
	}
	if err := os.MkdirAll(filepath.Join(dir, "blobs"), 0o755); err != nil {
		return nil, fmt.Errorf("create cache directory: %w", err)
	}
	c := &Cache{
		dir:      dir,
		maxItems: maxItems,
		index:    make(map[string]provenance.Envelope),
		keys:     make(map[string]string),
		onEvict:  onEvict,
	}
	if err := c.rebuild(); err != nil {
		return nil, err
	}
	if err := c.loadKeyIndex(); err != nil {
		return nil, err
	}
	return c, nil
}

func blobPath(dir, resultID string) string {
	return filepath.Join(dir, "blobs", resultID+".json")
}

// PathFor exposes the on-disk location used for resultID.
func (c *Cache) PathFor(resultID string) string {
	return blobPath(c.dir, resultID)
}

// rebuild loads every envelope from disk so LRU state survives restarts.
func (c *Cache) rebuild() error {
	entries, err := os.ReadDir(filepath.Join(c.dir, "blobs"))
	if err != nil {
		return fmt.Errorf("read cache blobs: %w", err)
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		data, err := os.ReadFile(filepath.Join(c.dir, "blobs", entry.Name()))
		if err != nil {
			return fmt.Errorf("read cache blob %s: %w", entry.Name(), err)
		}
		var envelope provenance.Envelope
		if err := json.Unmarshal(data, &envelope); err != nil {
			return fmt.Errorf("parse cache blob %s: %w", entry.Name(), err)
		}
		c.index[envelope.ID] = envelope
		c.order = append(c.order, envelope.ID)
	}
	return nil
}
