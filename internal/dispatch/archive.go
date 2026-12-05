package dispatch

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

type Archive struct {
	path    string
	mu      sync.Mutex
	records []AuditRecord
}

func OpenArchive(path string) (*Archive, error) {
	if path == "" {
		return nil, errors.New("archive path is required")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("create archive directory: %w", err)
	}
	archive := &Archive{path: path}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return archive, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read archive: %w", err)
	}
	if len(data) > 0 {
		if err := json.Unmarshal(data, &archive.records); err != nil {
			return nil, fmt.Errorf("decode archive %s: %w", path, err)
		}
	}
	if archive.records == nil {
		archive.records = []AuditRecord{}
	}
	return archive, nil
}

func (a *Archive) Append(records ...AuditRecord) error {
	if len(records) == 0 {
		return nil
	}
	return a.AppendBatch(records)
}

func (a *Archive) AppendBatch(records []AuditRecord) error {
	if len(records) == 0 {
		return nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()

	next := make([]AuditRecord, 0, len(a.records)+len(records))
	next = append(next, a.records...)
	next = append(next, records...)
	if err := a.write(next); err != nil {
		return err
	}
	a.records = next
	return nil
}

func (a *Archive) write(records []AuditRecord) error {
	dir := filepath.Dir(a.path)
	file, err := os.CreateTemp(dir, ".archive-*.json")
	if err != nil {
		return fmt.Errorf("create archive temp file: %w", err)
	}
	tempPath := file.Name()
	defer os.Remove(tempPath)

	encoder := json.NewEncoder(file)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(records); err != nil {
		file.Close()
		return fmt.Errorf("encode archive: %w", err)
	}
	if err := file.Chmod(0o644); err != nil {
		file.Close()
		return fmt.Errorf("chmod archive: %w", err)
	}
	if err := file.Sync(); err != nil {
		file.Close()
		return fmt.Errorf("sync archive: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close archive: %w", err)
	}
	if err := os.Rename(tempPath, a.path); err != nil {
		return fmt.Errorf("replace archive: %w", err)
	}
	return nil
}

func (a *Archive) List(taskID string) []AuditRecord {
	a.mu.Lock()
	defer a.mu.Unlock()
	result := make([]AuditRecord, 0, len(a.records))
	for _, record := range a.records {
		if taskID != "" && !recordHasTask(record, taskID) {
			continue
		}
		result = append(result, cloneAuditRecord(record))
	}
	return result
}

func (a *Archive) Count() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.records)
}

func (a *Archive) FilePath() string {
	return a.path
}

func recordHasTask(record AuditRecord, taskID string) bool {
	for _, lock := range record.TaskLocks {
		if lock.Before.ID == taskID || lock.After.ID == taskID {
			return true
		}
	}
	return false
}

func cloneAuditRecord(record AuditRecord) AuditRecord {
	clone := record
	clone.TaskLocks = append([]TaskLock(nil), record.TaskLocks...)
	clone.Rationale = append([]string(nil), record.Rationale...)
	clone.TransferTargets = append([]TransferTarget(nil), record.TransferTargets...)
	clone.LoadSnapshot.Before = append([]QueueOccupancy(nil), record.LoadSnapshot.Before...)
	clone.LoadSnapshot.After = append([]QueueOccupancy(nil), record.LoadSnapshot.After...)
	clone.LoadSnapshot.Diff = append([]QueueDiff(nil), record.LoadSnapshot.Diff...)
	return clone
}
