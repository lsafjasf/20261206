// Package mockapi serves sample CSV files from the local testdata directory,
// including mixed-encoding files and nested-quote edge cases.
package mockapi

import (
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// File describes one available mock dataset.
type File struct {
	Name        string `json:"name"`
	Path        string `json:"path"`
	Description string `json:"description"`
	Size        int64  `json:"size"`
}

var descriptions = map[string]string{
	"orders_utf8.csv":  "UTF-8, comma delimited, nested quotes",
	"orders_gbk.csv":   "GBK encoded Chinese headers and values",
	"products_mix.csv": "GBK body with a stray UTF-8 row and quoted commas",
	"leads_semi.csv":   "UTF-16LE BOM, semicolon delimited, bad rows included",
}

// Store reads fixtures from a local directory; no network access is involved.
type Store struct {
	dir string
}

func NewStore(dir string) *Store { return &Store{dir: dir} }

// List returns the available fixtures sorted by name.
func (s *Store) List() ([]File, error) {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return nil, err
	}
	files := make([]File, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".csv") {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			return nil, err
		}
		desc := descriptions[entry.Name()]
		if desc == "" {
			desc = "local CSV fixture"
		}
		files = append(files, File{
			Name:        entry.Name(),
			Path:        filepath.Join(s.dir, entry.Name()),
			Description: desc,
			Size:        info.Size(),
		})
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Name < files[j].Name })
	return files, nil
}

// Read loads one fixture's raw bytes.
func (s *Store) Read(name string) ([]byte, error) {
	if strings.ContainsAny(name, `/\`) || filepath.Base(name) != name {
		return nil, errors.New("invalid fixture name")
	}
	return os.ReadFile(filepath.Join(s.dir, name))
}
