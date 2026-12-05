package datacard

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

func LoadArchive(path string) (*Archive, error) {
	if path == "" {
		return &Archive{}, nil
	}
	bytes, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return &Archive{}, nil
		}
		return nil, fmt.Errorf("read archive %s: %w", path, err)
	}
	var archive Archive
	if err := json.Unmarshal(bytes, &archive); err != nil {
		return nil, fmt.Errorf("parse archive %s: %w", path, err)
	}
	normalizeArchive(&archive)
	return &archive, nil
}

func normalizeArchive(archive *Archive) {
	if archive.ArchiveVersion == 0 {
		archive.ArchiveVersion = ArchiveVersion
	}
	if archive.Datasets == nil {
		archive.Datasets = map[string]DatasetSeed{}
	}
	if archive.Cards == nil {
		archive.Cards = map[string]DataCard{}
	}
	if archive.Overrides == nil {
		archive.Overrides = map[string]Provenance{}
	}
	if archive.Revisions == nil {
		archive.Revisions = []SegmentRevision{}
	}
	if archive.Events == nil {
		archive.Events = []ControlEvent{}
	}
	if archive.CardGenerations == nil {
		archive.CardGenerations = map[string]int64{}
	}
}

func SaveArchive(path string, archive *Archive) error {
	if path == "" {
		return nil
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create archive directory: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".archive-*.tmp")
	if err != nil {
		return fmt.Errorf("create temporary archive: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)

	encoder := json.NewEncoder(tmp)
	encoder.SetIndent("", "  ")
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(archive); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("encode archive: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("sync archive: %w", err)
	}
	if err := os.Chmod(tmpName, 0o644); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("normalize archive permissions: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close archive: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("replace archive: %w", err)
	}
	return nil
}

func ReadArchiveJSON(path string) ([]byte, error) {
	return os.ReadFile(path)
}
