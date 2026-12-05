package cache

import (
	"encoding/json"
	"fmt"
	"os"

	"tooltrace/internal/provenance"
)

// Get returns a cached envelope. Hits move the entry to the MRU position,
// preserving the full envelope including its original provenance.
func (c *Cache) Get(resultID string) (provenance.Envelope, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	envelope, ok := c.index[resultID]
	if !ok {
		return provenance.Envelope{}, false
	}
	c.touch(resultID)
	return envelope, true
}

// Put writes an envelope to disk and enforces the LRU capacity.
func (c *Cache) Put(envelope provenance.Envelope) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	data, err := json.MarshalIndent(envelope, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal cache envelope: %w", err)
	}
	path := blobPath(c.dir, envelope.ID)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return fmt.Errorf("write cache blob: %w", err)
	}

	if _, exists := c.index[envelope.ID]; !exists {
		c.order = append(c.order, envelope.ID)
	}
	c.index[envelope.ID] = envelope
	c.touch(envelope.ID)
	c.evictIfNeededLocked("lru-capacity")
	return nil
}

// Evict removes one entry explicitly, used by the admin HTTP endpoint.
func (c *Cache) Evict(resultID, reason string) (provenance.Envelope, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	envelope, ok := c.index[resultID]
	if !ok {
		return provenance.Envelope{}, false
	}
	c.removeLocked(resultID, reason)
	return envelope, true
}

// Len reports the number of active cache entries.
func (c *Cache) Len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.index)
}

func (c *Cache) touch(resultID string) {
	for i, id := range c.order {
		if id == resultID {
			c.order = append(c.order[:i], c.order[i+1:]...)
			break
		}
	}
	c.order = append(c.order, resultID)
}

func (c *Cache) evictIfNeededLocked(reason string) {
	for len(c.order) > c.maxItems {
		victim := c.order[0]
		c.removeLocked(victim, reason)
	}
}

func (c *Cache) removeLocked(resultID, reason string) {
	envelope, ok := c.index[resultID]
	if !ok {
		return
	}
	delete(c.index, resultID)
	for key, mapped := range c.keys {
		if mapped == resultID {
			delete(c.keys, key)
		}
	}
	if err := c.persistKeyIndex(); err != nil {
		fmt.Fprintf(os.Stderr, "cache: persist key index: %v\n", err)
	}
	for i, id := range c.order {
		if id == resultID {
			c.order = append(c.order[:i], c.order[i+1:]...)
			break
		}
	}
	if err := os.Remove(blobPath(c.dir, resultID)); err != nil && !os.IsNotExist(err) {
		fmt.Fprintf(os.Stderr, "cache: remove blob %s: %v\n", resultID, err)
	}
	if c.onEvict != nil {
		c.onEvict(envelope, reason)
	}
}
