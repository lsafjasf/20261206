package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

type Store struct {
	mu    sync.RWMutex
	dir   string
	state State
	now   func() time.Time
}

type diskState struct {
	SchemaVersion int       `json:"schemaVersion"`
	UpdatedAt     time.Time `json:"updatedAt"`
	Runs          []Run     `json:"runs"`
}

func NewStore(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("create data directory: %w", err)
	}
	store := &Store{
		dir: dir,
		now: time.Now,
		state: State{
			SchemaVersion: SchemaVersion,
			Runs:          []Run{},
			Archive:       []ArchiveRecord{},
		},
	}
	if err := store.load(); err != nil {
		return nil, err
	}
	return store, nil
}

func (store *Store) load() error {
	statePath := filepath.Join(store.dir, "state.json")
	data, err := os.ReadFile(statePath)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("read state: %w", err)
	}
	if err == nil {
		var disk diskState
		if err := json.Unmarshal(data, &disk); err != nil {
			return fmt.Errorf("decode state: %w", err)
		}
		store.state.SchemaVersion = disk.SchemaVersion
		store.state.UpdatedAt = disk.UpdatedAt
		store.state.Runs = disk.Runs
	}

	archivePath := filepath.Join(store.dir, "archive.json")
	archiveData, err := os.ReadFile(archivePath)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("read archive: %w", err)
	}
	if err == nil {
		if err := json.Unmarshal(archiveData, &store.state.Archive); err != nil {
			return fmt.Errorf("decode archive: %w", err)
		}
	}
	if store.state.SchemaVersion == 0 {
		store.state.SchemaVersion = SchemaVersion
	}
	return nil
}

func (store *Store) Update(fn func(*State) error) error {
	store.mu.Lock()
	defer store.mu.Unlock()
	if err := fn(&store.state); err != nil {
		return err
	}
	store.state.SchemaVersion = SchemaVersion
	store.state.UpdatedAt = store.now().UTC()
	return store.saveLocked()
}

func (store *Store) saveLocked() error {
	disk := diskState{
		SchemaVersion: store.state.SchemaVersion,
		UpdatedAt:     store.state.UpdatedAt,
		Runs:          store.state.Runs,
	}
	if err := writeJSONFile(filepath.Join(store.dir, "state.json"), disk); err != nil {
		return fmt.Errorf("write state: %w", err)
	}
	if err := writeJSONFile(filepath.Join(store.dir, "archive.json"), store.state.Archive); err != nil {
		return fmt.Errorf("write archive: %w", err)
	}
	return nil
}

func writeJSONFile(path string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func (store *Store) ListRuns() []Run {
	store.mu.RLock()
	defer store.mu.RUnlock()
	runs := make([]Run, 0, len(store.state.Runs))
	for _, run := range store.state.Runs {
		runs = append(runs, cloneRun(run))
	}
	sort.Slice(runs, func(i, j int) bool {
		return runs[i].CreatedAt.After(runs[j].CreatedAt)
	})
	return runs
}

func (store *Store) GetRun(id string) (Run, bool) {
	store.mu.RLock()
	defer store.mu.RUnlock()
	for _, run := range store.state.Runs {
		if run.ID == id {
			return cloneRun(run), true
		}
	}
	return Run{}, false
}

func (store *Store) ArchiveRecords(actor Actor) ([]ArchiveRecord, error) {
	if !actor.Can(PermissionArchiveRead) {
		return nil, ErrForbidden
	}
	store.mu.RLock()
	defer store.mu.RUnlock()
	records := make([]ArchiveRecord, 0, len(store.state.Archive))
	for _, record := range store.state.Archive {
		if CanViewArchive(actor, record) {
			records = append(records, cloneArchive(record))
		}
	}
	sort.Slice(records, func(i, j int) bool {
		return records[i].CreatedAt.After(records[j].CreatedAt)
	})
	return records, nil
}

func (store *Store) DataDir() string {
	return store.dir
}

func cloneRun(run Run) Run {
	run.Baseline.Variants = append([]string(nil), run.Baseline.Variants...)
	run.Baseline.Protected = append([]ProtectedFragment(nil), run.Baseline.Protected...)
	run.Baseline.FailureDefinitions = append([]FailureDefinition(nil), run.Baseline.FailureDefinitions...)
	run.Branches = append([]Branch(nil), run.Branches...)
	for index := range run.Branches {
		run.Branches[index].Attempts = cloneAttempts(run.Branches[index].Attempts)
	}
	run.Snapshots = append([]Snapshot(nil), run.Snapshots...)
	for index := range run.Snapshots {
		run.Snapshots[index].Validation = cloneValidation(run.Snapshots[index].Validation)
	}
	return run
}

func cloneAttempts(attempts []Attempt) []Attempt {
	result := append([]Attempt(nil), attempts...)
	for index := range result {
		result[index].Validation = cloneValidation(result[index].Validation)
		result[index].IgnoredFailures = append([]string(nil), result[index].IgnoredFailures...)
	}
	return result
}

func cloneValidation(validation Validation) Validation {
	validation.Checks = append([]FragmentCheck(nil), validation.Checks...)
	validation.Missing = append([]string(nil), validation.Missing...)
	validation.Added = append([]string(nil), validation.Added...)
	return validation
}

func cloneArchive(record ArchiveRecord) ArchiveRecord {
	record.Permissions = append([]string(nil), record.Permissions...)
	record.VisibleTo = append([]Role(nil), record.VisibleTo...)
	record.BranchIDs = append([]string(nil), record.BranchIDs...)
	record.InputVariants = append([]string(nil), record.InputVariants...)
	record.FailureDefinitions = append([]FailureDefinition(nil), record.FailureDefinitions...)
	record.IgnoredFailures = append([]string(nil), record.IgnoredFailures...)
	return record
}

var ErrForbidden = errors.New("forbidden")
