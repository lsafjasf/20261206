package cache

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"tooltrace/internal/provenance"
)

func (c *Cache) indexPath() string { return filepath.Join(c.dir, "keys.json") }

func (c *Cache) loadKeyIndex() error {
	data, err := os.ReadFile(c.indexPath())
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("read key index: %w", err)
	}
	if err := json.Unmarshal(data, &c.keys); err != nil {
		return fmt.Errorf("parse key index: %w", err)
	}
	return nil
}

// persistKeyIndex writes the key mapping alongside the blob directory.
func (c *Cache) persistKeyIndex() error {
	data, err := json.MarshalIndent(c.keys, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal key index: %w", err)
	}
	tmp := c.indexPath() + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return fmt.Errorf("write key index: %w", err)
	}
	if err := os.Rename(tmp, c.indexPath()); err != nil {
		return fmt.Errorf("commit key index: %w", err)
	}
	return nil
}

// GetByKey resolves a call key to its envelope, moving it to MRU on hit.
func (c *Cache) GetByKey(key string) (provenance.Envelope, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	resultID, ok := c.keys[key]
	if !ok {
		return provenance.Envelope{}, false
	}
	envelope, ok := c.index[resultID]
	if !ok {
		return provenance.Envelope{}, false
	}
	c.touch(resultID)
	return envelope, true
}

// PutKey binds a call key to an already stored result ID.
func (c *Cache) PutKey(key, resultID string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.keys[key] = resultID
	return c.persistKeyIndex()
}
