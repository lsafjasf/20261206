// Package dataset loads the local mock corpus shipped as embedded JSON and
// design-draft assets. Embedding keeps the service and tests independent of
// the process working directory.
package dataset

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"

	"designspec/internal/domain"
	"designspec/internal/versionx"
)

//go:embed data
var dataFS embed.FS

// DataFS is the embedded data directory rooted at "data".
func DataFS() fs.FS {
	sub, err := fs.Sub(dataFS, "data")
	if err != nil {
		panic(err)
	}
	return sub
}

// Load reads and decodes every mock JSON file and assembles a Dataset.
func Load() (*domain.Dataset, error) {
	d := &domain.Dataset{}
	if err := readJSON("components.json", &d.Components); err != nil {
		return nil, err
	}
	if err := readJSON("evidence.json", &d.Evidence); err != nil {
		return nil, err
	}
	if err := readJSON("drafts.json", &d.Drafts); err != nil {
		return nil, err
	}
	if err := readJSON("version_snapshots.json", &d.VersionSnapshots); err != nil {
		return nil, err
	}
	if err := readJSON("pages.json", &d.Pages); err != nil {
		return nil, err
	}
	d.Schema = "designspec/mock-dataset/v1"
	return d, nil
}

func readJSON(name string, dst any) error {
	raw, err := dataFS.ReadFile("data/" + name)
	if err != nil {
		return fmt.Errorf("read mock %s: %w", name, err)
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		return fmt.Errorf("decode mock %s: %w", name, err)
	}
	return nil
}

// AssetBytes returns the bytes of a draft asset identified by its
// data-relative asset_path (for example "assets/draft-checkout/btn.svg").
func AssetBytes(assetPath string) ([]byte, error) {
	return dataFS.ReadFile("data/" + assetPath)
}

// AssetExists reports whether a draft asset is present in the embed.
func AssetExists(assetPath string) bool {
	info, err := fs.Stat(dataFS, "data/"+assetPath)
	return err == nil && !info.IsDir()
}

// ComponentIndex returns component id -> Component.
func ComponentIndex(d *domain.Dataset) map[string]domain.Component {
	out := make(map[string]domain.Component, len(d.Components))
	for _, c := range d.Components {
		out[c.ComponentID] = c
	}
	return out
}

// EvidenceIndex returns evidence id -> Evidence.
func EvidenceIndex(d *domain.Dataset) map[string]domain.Evidence {
	out := make(map[string]domain.Evidence, len(d.Evidence))
	for _, e := range d.Evidence {
		out[e.EvidenceID] = e
	}
	return out
}

// VersionsOfComponent returns the distinct released/draft versions that have
// evidence for a component, sorted by release date ascending.
func VersionsOfComponent(d *domain.Dataset, componentID string) []string {
	seen := map[string]bool{}
	for _, e := range d.Evidence {
		if e.ComponentID == componentID {
			seen[e.Version] = true
		}
	}
	out := make([]string, 0, len(seen))
	for v := range seen {
		out = append(out, v)
	}
	return versionx.Sort(out)
}
