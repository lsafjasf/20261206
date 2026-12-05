// Command genmock renders the local mock design-spec corpus (JSON plus SVG
// draft assets and source documents) into internal/dataset/data, which is
// embedded by the service. Run it after changing mockgen.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"designspec/internal/mockgen"
)

func main() {
	outDir := flag.String("out", "internal/dataset/data", "directory to write mock data into")
	flag.Parse()
	if err := run(*outDir); err != nil {
		fmt.Fprintln(os.Stderr, "genmock:", err)
		os.Exit(1)
	}
	fmt.Printf("genmock: wrote corpus to %s\n", *outDir)
}

func run(outDir string) error {
	ds := mockgen.Build()
	files := map[string]any{
		"components.json":        ds.Components,
		"evidence.json":          ds.Evidence,
		"drafts.json":            ds.Drafts,
		"version_snapshots.json": ds.VersionSnapshots,
		"pages.json":             ds.Pages,
	}
	for name, payload := range files {
		path := filepath.Join(outDir, name)
		if err := writeJSON(path, payload); err != nil {
			return err
		}
		fmt.Printf("  wrote %s (%d bytes)\n", path, fileSize(path))
	}
	for rel, content := range mockgen.AssetContents() {
		path := filepath.Join(outDir, filepath.FromSlash(rel))
		if err := writeText(path, content); err != nil {
			return err
		}
	}
	for rel, content := range mockgen.SourceDocs() {
		path := filepath.Join(outDir, filepath.FromSlash(rel))
		if err := writeText(path, content); err != nil {
			return err
		}
	}
	return nil
}

func writeJSON(path string, v any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	return os.WriteFile(path, raw, 0o644)
}

func writeText(path, content string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(content), 0o644)
}

func fileSize(path string) int64 {
	info, err := os.Stat(path)
	if err != nil {
		return -1
	}
	return info.Size()
}
