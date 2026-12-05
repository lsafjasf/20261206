// Package callsnapshot loads caller snapshots from disk and validates their
// declared SHA-256 digests before they are allowed into the scan.
package callsnapshot

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"deprecatedapi/internal/model"
)

type ManifestVersion struct {
	CallerID string
	Version  model.CallerVersion
}

type Validation struct {
	SnapshotID    string `json:"snapshotId"`
	CallerID      string `json:"callerId"`
	CallerVersion string `json:"callerVersion"`
	File          string `json:"file"`
	SHA256        string `json:"sha256"`
	Validated     bool   `json:"validated"`
}

type Loader struct {
	root        string
	callers     map[string]model.Caller
	snapshots   map[string]model.CallSnapshot
	manifests   map[string]ManifestVersion
	validations map[string]Validation
}

func Load(manifestPath, root string) (*Loader, error) {
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		return nil, fmt.Errorf("read caller manifest: %w", err)
	}
	var file model.CallersFile
	if err := json.Unmarshal(data, &file); err != nil {
		return nil, fmt.Errorf("decode caller manifest: %w", err)
	}
	l := &Loader{
		root:        root,
		callers:     map[string]model.Caller{},
		snapshots:   map[string]model.CallSnapshot{},
		manifests:   map[string]ManifestVersion{},
		validations: map[string]Validation{},
	}
	for _, caller := range file.Callers {
		if caller.ID == "" {
			return nil, errors.New("caller id is required")
		}
		if _, exists := l.callers[caller.ID]; exists {
			return nil, fmt.Errorf("duplicate caller %q", caller.ID)
		}
		copyCaller := caller
		copyCaller.Versions = nil
		l.callers[caller.ID] = copyCaller
		seenVersions := map[string]bool{}
		for _, cv := range caller.Versions {
			if cv.Version == "" || cv.ReleaseBatch == "" || cv.SnapshotID == "" || cv.SnapshotFile == "" || cv.SHA256 == "" {
				return nil, fmt.Errorf("caller %q has an incomplete version entry", caller.ID)
			}
			if seenVersions[cv.Version] {
				return nil, fmt.Errorf("caller %q repeats version %q", caller.ID, cv.Version)
			}
			seenVersions[cv.Version] = true
			if _, exists := l.manifests[cv.SnapshotID]; exists {
				return nil, fmt.Errorf("duplicate call snapshot id %q", cv.SnapshotID)
			}
			if err := l.loadSnapshot(caller.ID, cv); err != nil {
				return nil, err
			}
			l.manifests[cv.SnapshotID] = ManifestVersion{CallerID: caller.ID, Version: cv}
		}
	}
	return l, nil
}

func (l *Loader) loadSnapshot(callerID string, cv model.CallerVersion) error {
	path := filepath.Join(l.root, filepath.Clean(cv.SnapshotFile))
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read call snapshot %q: %w", cv.SnapshotID, err)
	}
	sum := sha256.Sum256(data)
	actual := hex.EncodeToString(sum[:])
	if !strings.EqualFold(actual, cv.SHA256) {
		return fmt.Errorf("call snapshot %q checksum mismatch: got %s want %s",
			cv.SnapshotID, actual, cv.SHA256)
	}
	var snapshot model.CallSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return fmt.Errorf("decode call snapshot %q: %w", cv.SnapshotID, err)
	}
	if snapshot.SnapshotID != cv.SnapshotID {
		return fmt.Errorf("snapshot id %q does not match manifest id %q", snapshot.SnapshotID, cv.SnapshotID)
	}
	if snapshot.CallerID != callerID || snapshot.CallerVersion != cv.Version {
		return fmt.Errorf("call snapshot %q caller/version does not match manifest", cv.SnapshotID)
	}
	if snapshot.ReleaseBatch != cv.ReleaseBatch {
		return fmt.Errorf("call snapshot %q release batch does not match manifest", cv.SnapshotID)
	}
	seenCalls := map[string]bool{}
	for _, call := range snapshot.Calls {
		if call.ID == "" || call.Language == "" || call.Package == "" ||
			call.PackageVersion == "" || call.SymbolID == "" ||
			call.File == "" || call.Line <= 0 || !call.Definition.Valid() {
			return fmt.Errorf("call snapshot %q contains an incomplete call", cv.SnapshotID)
		}
		if seenCalls[call.ID] {
			return fmt.Errorf("call snapshot %q repeats call site %q", cv.SnapshotID, call.ID)
		}
		seenCalls[call.ID] = true
	}
	l.snapshots[cv.SnapshotID] = snapshot
	l.validations[cv.SnapshotID] = Validation{
		SnapshotID:    cv.SnapshotID,
		CallerID:      callerID,
		CallerVersion: cv.Version,
		File:          path,
		SHA256:        actual,
		Validated:     true,
	}
	return nil
}

func (l *Loader) Callers() []model.Caller {
	out := make([]model.Caller, 0, len(l.callers))
	for _, caller := range l.callers {
		copyCaller := caller
		copyCaller.Versions = l.Versions(caller.ID)
		out = append(out, copyCaller)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (l *Loader) Caller(id string) (model.Caller, bool) {
	caller, ok := l.callers[id]
	if !ok {
		return model.Caller{}, false
	}
	caller.Versions = l.Versions(id)
	return caller, true
}

func (l *Loader) Versions(callerID string) []model.CallerVersion {
	out := make([]model.CallerVersion, 0)
	for _, manifest := range l.manifests {
		if manifest.CallerID == callerID {
			out = append(out, manifest.Version)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Version < out[j].Version })
	return out
}

func (l *Loader) SnapshotID(callerID, version string) (string, bool) {
	for snapshotID, manifest := range l.manifests {
		if manifest.CallerID == callerID && manifest.Version.Version == version {
			return snapshotID, true
		}
	}
	return "", false
}

func (l *Loader) Snapshot(id string) (model.CallSnapshot, bool) {
	snapshot, ok := l.snapshots[id]
	return snapshot, ok
}

func (l *Loader) Validation(id string) (Validation, bool) {
	validation, ok := l.validations[id]
	return validation, ok
}

func (l *Loader) Validations() []Validation {
	out := make([]Validation, 0, len(l.validations))
	for _, validation := range l.validations {
		out = append(out, validation)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].SnapshotID < out[j].SnapshotID })
	return out
}
