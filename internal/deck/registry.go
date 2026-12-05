package deck

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
)

// Registry holds every loaded deck version keyed by deck id and version.
type Registry struct {
	decks map[string]map[string]*Deck
}

// NewRegistry returns an empty registry.
func NewRegistry() *Registry {
	return &Registry{decks: map[string]map[string]*Deck{}}
}

// LoadDir reads every *.json deck snapshot from dir (non-recursive).
func LoadDir(dir string) (*Registry, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("read deck dir %q: %w", dir, err)
	}
	registry := NewRegistry()
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".json" {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("read %q: %w", path, err)
		}
		var d Deck
		if err := json.Unmarshal(raw, &d); err != nil {
			return nil, fmt.Errorf("parse %q: %w", path, err)
		}
		if d.DeckID == "" || d.Version == "" {
			return nil, fmt.Errorf("parse %q: deckId and version are required", path)
		}
		if err := registry.Add(&d); err != nil {
			return nil, fmt.Errorf("load %q: %w", path, err)
		}
	}
	return registry, nil
}

// Add registers a deck version, rejecting duplicate page ids within a deck.
func (r *Registry) Add(d *Deck) error {
	seen := map[string]bool{}
	for _, p := range d.Pages {
		if p.PageID == "" {
			return fmt.Errorf("deck %s %s: page with empty pageId", d.DeckID, d.Version)
		}
		if seen[p.PageID] {
			return fmt.Errorf("deck %s %s: duplicate pageId %q", d.DeckID, d.Version, p.PageID)
		}
		seen[p.PageID] = true
	}
	if r.decks[d.DeckID] == nil {
		r.decks[d.DeckID] = map[string]*Deck{}
	}
	r.decks[d.DeckID][d.Version] = d
	return nil
}

// Get returns a specific deck version.
func (r *Registry) Get(deckID, version string) (*Deck, error) {
	versions, ok := r.decks[deckID]
	if !ok {
		return nil, fmt.Errorf("unknown deck %q", deckID)
	}
	d, ok := versions[version]
	if !ok {
		return nil, fmt.Errorf("deck %q has no version %q (known: %v)", deckID, version, r.Versions(deckID))
	}
	return d, nil
}

// Versions returns the sorted version labels available for a deck.
func (r *Registry) Versions(deckID string) []string {
	versions := r.decks[deckID]
	if versions == nil {
		return nil
	}
	out := make([]string, 0, len(versions))
	for v := range versions {
		out = append(out, v)
	}
	sort.Strings(out)
	return out
}

// DeckIDs returns the sorted ids of every loaded deck.
func (r *Registry) DeckIDs() []string {
	out := make([]string, 0, len(r.decks))
	for id := range r.decks {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}
