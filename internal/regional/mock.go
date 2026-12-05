// Package regional loads regional terminology variants from a local mock
// JSON file. No network calls are performed.
package regional

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// Variant overrides the preferred translation for one region.
type Variant struct {
	Region      string `json:"region"`
	Translation string `json:"translation"`
	Note        string `json:"note,omitempty"`
}

// RegionalEntry groups variants of a term surface per language pair/domain.
type Entry struct {
	LanguagePair string    `json:"languagePair"`
	Domain       string    `json:"domain"`
	Surface      string    `json:"surface"`
	Variants     []Variant `json:"variants"`
}

// Provider serves regional differences from local mock data.
type Provider struct {
	entries []Entry
	byKey   map[string][]Variant
}

// LoadProvider reads mock data from <dataDir>/regional/regional.json.
func LoadProvider(dataDir string) (*Provider, error) {
	path := filepath.Join(dataDir, "regional", "regional.json")
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read regional mock %s: %w", path, err)
	}
	var entries []Entry
	if err := json.Unmarshal(b, &entries); err != nil {
		return nil, fmt.Errorf("decode regional mock: %w", err)
	}
	p := &Provider{entries: entries, byKey: map[string][]Variant{}}
	for _, e := range entries {
		for _, v := range e.Variants {
			k := key(e.LanguagePair, e.Domain, v.Region, e.Surface)
			p.byKey[k] = append(p.byKey[k], v)
		}
	}
	return p, nil
}

func key(languagePair, dom, region, surface string) string {
	return languagePair + "|" + dom + "|" + region + "|" + surface
}

// Lookup returns the regional override of a surface, if one exists.
func (p *Provider) Lookup(languagePair, dom, region, surface string) (Variant, bool) {
	for _, v := range p.byKey[key(languagePair, dom, region, surface)] {
		return v, true
	}
	return Variant{}, false
}

// Entries returns all mock entries (used by diagnostics).
func (p *Provider) Entries() []Entry { return p.entries }

// EnsureLoaded is a small helper used by seed setup.
func EnsureLoaded(dataDir string, seed []Entry) error {
	path := filepath.Join(dataDir, "regional", "regional.json")
	if _, err := os.Stat(path); err == nil {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(seed, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o644)
}
