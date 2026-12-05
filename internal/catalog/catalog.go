// Package catalog loads the local repository version catalog and resolves
// stable symbol IDs to definitions. It never infers a symbol move from a
// qualified name alone.
package catalog

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"

	"deprecatedapi/internal/model"
)

type Relocation struct {
	SymbolID          string            `json:"symbolId"`
	FromRepoVersion   string            `json:"fromRepoVersion"`
	ToRepoVersion     string            `json:"toRepoVersion"`
	FromQualifiedName string            `json:"fromQualifiedName,omitempty"`
	ToQualifiedName   string            `json:"toQualifiedName,omitempty"`
	FromDefinition    *model.Definition `json:"fromDefinition,omitempty"`
	ToDefinition      *model.Definition `json:"toDefinition,omitempty"`
	Status            string            `json:"status"`
}

type Catalog struct {
	repositories map[string]model.Repository
	versions     map[string]model.RepositoryVersion
	byPackage    map[string]string
}

func Load(path string) (*Catalog, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read catalog: %w", err)
	}
	var file model.CatalogFile
	if err := json.Unmarshal(data, &file); err != nil {
		return nil, fmt.Errorf("decode catalog: %w", err)
	}
	return New(file)
}

func New(file model.CatalogFile) (*Catalog, error) {
	if len(file.Repositories) == 0 {
		return nil, errors.New("catalog has no repositories")
	}
	c := &Catalog{
		repositories: map[string]model.Repository{},
		versions:     map[string]model.RepositoryVersion{},
		byPackage:    map[string]string{},
	}
	for _, repo := range file.Repositories {
		if repo.ID == "" || repo.Language == "" || repo.Package == "" {
			return nil, errors.New("repository id, language and package are required")
		}
		if _, exists := c.repositories[repo.ID]; exists {
			return nil, fmt.Errorf("duplicate repository %q", repo.ID)
		}
		c.repositories[repo.ID] = repo
		for _, version := range repo.Versions {
			if version.ID == "" || version.Version == "" || version.ReleaseBatch == "" {
				return nil, fmt.Errorf("repository %q has an incomplete version", repo.ID)
			}
			if _, exists := c.versions[version.ID]; exists {
				return nil, fmt.Errorf("duplicate repository version %q", version.ID)
			}
			seen := map[string]bool{}
			for _, symbol := range version.Symbols {
				if symbol.ID == "" || symbol.QualifiedName == "" {
					return nil, fmt.Errorf("version %q has an incomplete symbol", version.ID)
				}
				if seen[symbol.ID] {
					return nil, fmt.Errorf("version %q repeats symbol %q", version.ID, symbol.ID)
				}
				seen[symbol.ID] = true
				if symbol.Definition.Valid() {
					continue
				}
				if symbol.Status != "removed" {
					return nil, fmt.Errorf("symbol %q has an invalid definition", symbol.ID)
				}
			}
			c.versions[version.ID] = version
			key := packageVersionKey(repo.Package, version.Version)
			if existing, exists := c.byPackage[key]; exists {
				return nil, fmt.Errorf("package %q version %q maps to both %q and %q",
					repo.Package, version.Version, existing, version.ID)
			}
			c.byPackage[key] = version.ID
		}
	}
	return c, nil
}

func packageVersionKey(pkg, version string) string {
	return pkg + "\x00" + version
}

func (c *Catalog) Repositories() []model.Repository {
	out := make([]model.Repository, 0, len(c.repositories))
	for _, repo := range c.repositories {
		out = append(out, repo)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (c *Catalog) Version(id string) (model.RepositoryVersion, bool) {
	version, ok := c.versions[id]
	return version, ok
}

func (c *Catalog) VersionByPackage(pkg, version string) (model.RepositoryVersion, bool) {
	id, ok := c.byPackage[packageVersionKey(pkg, version)]
	if !ok {
		return model.RepositoryVersion{}, false
	}
	resolved, ok := c.versions[id]
	return resolved, ok
}

func (c *Catalog) Symbol(versionID, symbolID string) (model.Symbol, bool) {
	version, ok := c.versions[versionID]
	if !ok {
		return model.Symbol{}, false
	}
	for _, symbol := range version.Symbols {
		if symbol.ID == symbolID {
			return symbol, true
		}
	}
	return model.Symbol{}, false
}

func (c *Catalog) SymbolAtDefinition(versionID string, definition model.Definition) (model.Symbol, bool) {
	version, ok := c.versions[versionID]
	if !ok {
		return model.Symbol{}, false
	}
	for _, symbol := range version.Symbols {
		if symbol.Definition.Key() == definition.Key() {
			return symbol, true
		}
	}
	return model.Symbol{}, false
}

func (c *Catalog) Relocate(symbolID, fromVersionID, toVersionID string) (Relocation, error) {
	result := Relocation{
		SymbolID:        symbolID,
		FromRepoVersion: fromVersionID,
		ToRepoVersion:   toVersionID,
		Status:          "missing",
	}
	from, ok := c.versions[fromVersionID]
	if !ok {
		return result, fmt.Errorf("unknown source repository version %q", fromVersionID)
	}
	to, ok := c.versions[toVersionID]
	if !ok {
		return result, fmt.Errorf("unknown target repository version %q", toVersionID)
	}
	fromSymbol, fromOK := symbolIn(from.Symbols, symbolID)
	toSymbol, toOK := symbolIn(to.Symbols, symbolID)
	if !fromOK && !toOK {
		return result, fmt.Errorf("symbol %q exists in neither version", symbolID)
	}
	if fromOK {
		definition := fromSymbol.Definition
		result.FromDefinition = &definition
		result.FromQualifiedName = fromSymbol.QualifiedName
	}
	if !toOK {
		result.Status = "removed"
		return result, nil
	}
	definition := toSymbol.Definition
	result.ToDefinition = &definition
	result.ToQualifiedName = toSymbol.QualifiedName
	if !fromOK {
		result.Status = "introduced"
		return result, nil
	}
	if fromSymbol.Definition.Key() == toSymbol.Definition.Key() &&
		fromSymbol.QualifiedName == toSymbol.QualifiedName {
		result.Status = "unchanged"
	} else {
		result.Status = "relocated"
	}
	return result, nil
}

func symbolIn(symbols []model.Symbol, id string) (model.Symbol, bool) {
	for _, symbol := range symbols {
		if symbol.ID == id {
			return symbol, true
		}
	}
	return model.Symbol{}, false
}
