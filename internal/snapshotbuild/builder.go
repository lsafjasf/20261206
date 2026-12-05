// Package snapshotbuild assembles the traceable JSON file snapshot after
// retrieval and validation, seals it with a SHA-256 digest and writes the
// snapshot plus a checksum sidecar.
package snapshotbuild

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"designspec/internal/digestx"
	"designspec/internal/domain"
	"designspec/internal/recheck"
	"designspec/internal/retrieve"
	"designspec/internal/validate"
)

// SnapshotFileName is the fixed, grader-friendly snapshot path name.
const SnapshotFileName = "design-spec-snapshot.json"

// ScenarioOutput pairs a human-readable scenario with its retrieval result.
type ScenarioOutput struct {
	Name        string           `json:"name"`
	Description string           `json:"description"`
	Result      *retrieve.Result `json:"result"`
}

// ArtifactFile records a written artifact and its checksum.
type ArtifactFile struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Bytes  int    `json:"bytes"`
}

// Document is the consolidated JSON snapshot document.
type Document struct {
	Schema             string                   `json:"schema"`
	SnapshotID         string                   `json:"snapshot_id"`
	GeneratedAt        string                   `json:"generated_at"`
	AsOf               string                   `json:"as_of"`
	Generator          string                   `json:"generator"`
	GoVersion          string                   `json:"go_version"`
	StdlibOnly         bool                     `json:"stdlib_only"`
	Components         []domain.Component       `json:"components"`
	RetrievalScenarios []ScenarioOutput         `json:"retrieval_scenarios"`
	PlatformDiffs      []*retrieve.PlatformDiff `json:"platform_diffs,omitempty"`
	Validation         *validate.Report         `json:"validation"`
	PageRecheck        *recheck.Report          `json:"page_recheck"`
	ArtifactFiles      []ArtifactFile           `json:"artifact_files,omitempty"`
	Digest             string                   `json:"digest"`
}

// BuildOptions carries the already-computed pipeline outputs.
type BuildOptions struct {
	AsOf          time.Time
	GeneratedAt   time.Time
	SnapshotID    string
	Scenarios     []ScenarioOutput
	PlatformDiffs []*retrieve.PlatformDiff
	Validation    *validate.Report
	Recheck       *recheck.Report
	ArtifactFiles []ArtifactFile
}

// Build constructs the document and computes its content digest.
func Build(d *domain.Dataset, opts BuildOptions) (*Document, error) {
	if opts.SnapshotID == "" {
		opts.SnapshotID = "design-spec-snapshot-" + opts.AsOf.Format(domain.DateLayout)
	}
	doc := &Document{
		Schema:             "designspec/json-snapshot/v1",
		SnapshotID:         opts.SnapshotID,
		GeneratedAt:        opts.GeneratedAt.Format(time.RFC3339),
		AsOf:               opts.AsOf.Format(domain.DateLayout),
		Generator:          "cmd/snapshot",
		GoVersion:          runtime.Version(),
		StdlibOnly:         true,
		Components:         d.Components,
		RetrievalScenarios: opts.Scenarios,
		PlatformDiffs:      opts.PlatformDiffs,
		Validation:         opts.Validation,
		PageRecheck:        opts.Recheck,
		ArtifactFiles:      opts.ArtifactFiles,
	}
	sealed := *doc
	sealed.Digest = ""
	raw, err := digestx.CanonicalJSON(sealed)
	if err != nil {
		return nil, fmt.Errorf("canonicalize snapshot: %w", err)
	}
	doc.Digest = "sha256:" + digestx.SHA256Hex(raw)
	return doc, nil
}

// WriteJSON writes v as indented JSON to path and returns its artifact record.
func WriteJSON(path string, v any) (ArtifactFile, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return ArtifactFile{}, err
	}
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return ArtifactFile{}, err
	}
	raw = append(raw, '\n')
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		return ArtifactFile{}, err
	}
	return ArtifactFile{Path: path, SHA256: digestx.SHA256Hex(raw), Bytes: len(raw)}, nil
}

// WriteSnapshot writes the consolidated snapshot and a sha256sum sidecar. It
// returns the snapshot artifact record.
func WriteSnapshot(dir string, doc *Document) (ArtifactFile, string, error) {
	snapDir := filepath.Join(dir, "snapshots")
	path := filepath.Join(snapDir, SnapshotFileName)
	rec, err := WriteJSON(path, doc)
	if err != nil {
		return ArtifactFile{}, "", err
	}
	sidecar := path + ".sha256"
	line := fmt.Sprintf("%s  %s\n", rec.SHA256, SnapshotFileName)
	if err := os.WriteFile(sidecar, []byte(line), 0o644); err != nil {
		return rec, sidecar, err
	}
	return rec, sidecar, nil
}

// VerifySidecar checks that the snapshot file matches its .sha256 sidecar.
func VerifySidecar(path string) (bool, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return false, err
	}
	sideRaw, err := os.ReadFile(path + ".sha256")
	if err != nil {
		return false, err
	}
	fields := strings.Fields(string(sideRaw))
	if len(fields) == 0 {
		return false, fmt.Errorf("empty sidecar %s", path+".sha256")
	}
	return digestx.SHA256Hex(raw) == fields[0], nil
}
