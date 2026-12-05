// Package store writes archives and receipt streams atomically. Archive modes
// are derived from the current caller's permission role and recorded on write.
package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"reviewgate/internal/model"
)

var (
	// ErrUnauthorized means the caller role is not allowed to archive.
	ErrUnauthorized = errors.New("caller role is not permitted to archive")
	// ErrUnknownRole means the role has no archive permission mapping.
	ErrUnknownRole = errors.New("unknown archive role")
)

// ModeForRole maps a permission role to the strictest useful file mode.
func ModeForRole(role string) (os.FileMode, error) {
	switch role {
	case "owner", "admin":
		return 0o600, nil
	case "reviewer", "auditor":
		return 0o640, nil
	case "viewer":
		return 0o644, nil
	case "":
		return 0, ErrUnauthorized
	default:
		return 0, fmt.Errorf("%w: %s", ErrUnknownRole, role)
	}
}

// WriteArchive writes a review-gate archive and records the effective mode.
// Existing stricter modes are preserved; broader modes are tightened.
func WriteArchive(path string, archive *model.Archive, role string) (model.Access, error) {
	requested, err := ModeForRole(role)
	if err != nil {
		return model.Access{}, err
	}
	final := requested
	preserved := false
	if info, statErr := os.Stat(path); statErr == nil {
		existing := info.Mode().Perm()
		if existing&^requested == 0 {
			final = existing
			preserved = true
		}
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return model.Access{}, statErr
	}
	archive.Access.FileMode = modeString(final)
	archive.Access.PreservedExistingMode = preserved
	if err := WriteJSON(path, archive, final); err != nil {
		return model.Access{}, err
	}
	return archive.Access, nil
}

// WriteJSON atomically replaces path using indent=2 JSON.
func WriteJSON(path string, value any, mode os.FileMode) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return writeAtomic(path, data, mode)
}

// WriteJSONL replaces path with one compact JSON object per line.
func WriteJSONL(path string, values []any, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	temp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tempName := temp.Name()
	defer os.Remove(tempName)
	if err := temp.Chmod(mode); err != nil {
		temp.Close()
		return err
	}
	encoder := json.NewEncoder(temp)
	for _, value := range values {
		if err := encoder.Encode(value); err != nil {
			temp.Close()
			return err
		}
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return os.Rename(tempName, path)
}

func writeAtomic(path string, data []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	temp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tempName := temp.Name()
	defer os.Remove(tempName)
	if err := temp.Chmod(mode); err != nil {
		temp.Close()
		return err
	}
	if _, err := temp.Write(data); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return os.Rename(tempName, path)
}

func modeString(mode os.FileMode) string {
	return fmt.Sprintf("%04o", uint32(mode.Perm()))
}
