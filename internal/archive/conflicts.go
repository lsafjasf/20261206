package archive

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"time"

	"regionpolicy/internal/domain"
)

type conflictIndex struct {
	UpdatedAt time.Time         `json:"updatedAt"`
	Conflicts []domain.Conflict `json:"conflicts"`
}

func (s *Store) SaveConflict(conflict *domain.Conflict) error {
	if conflict == nil || conflict.ID == "" {
		return domain.NewValidationError("冲突缺少 ID")
	}
	if err := safeName(conflict.ID); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	filePath := filepath.Join(s.root, conflictDir, conflict.ID+".json")
	if err := atomicWriteJSON(filePath, conflict); err != nil {
		return err
	}

	indexPath := filepath.Join(s.root, conflictIndexPath)
	index := conflictIndex{UpdatedAt: nowTimestamp(), Conflicts: make([]domain.Conflict, 0)}
	if data, err := os.ReadFile(indexPath); err == nil {
		_ = json.Unmarshal(data, &index)
	}
	replaced := false
	for i := range index.Conflicts {
		if index.Conflicts[i].ID == conflict.ID {
			index.Conflicts[i] = *conflict
			replaced = true
			break
		}
	}
	if !replaced {
		index.Conflicts = append(index.Conflicts, *conflict)
	}
	sort.SliceStable(index.Conflicts, func(i, j int) bool {
		return index.Conflicts[i].ID < index.Conflicts[j].ID
	})
	return atomicWriteJSON(indexPath, index)
}

func (s *Store) ListConflicts() ([]domain.Conflict, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	indexPath := filepath.Join(s.root, conflictIndexPath)
	if data, err := os.ReadFile(indexPath); err == nil {
		var index conflictIndex
		if err := json.Unmarshal(data, &index); err != nil {
			return nil, err
		}
		return append([]domain.Conflict(nil), index.Conflicts...), nil
	}
	directory := filepath.Join(s.root, conflictDir)
	entries, err := os.ReadDir(directory)
	if err != nil {
		if os.IsNotExist(err) {
			return []domain.Conflict{}, nil
		}
		return nil, err
	}
	result := make([]domain.Conflict, 0)
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".json" || entry.Name() == "index.json" {
			continue
		}
		var item domain.Conflict
		if err := readJSON(filepath.Join(directory, entry.Name()), &item); err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	sort.SliceStable(result, func(i, j int) bool { return result[i].ID < result[j].ID })
	return result, nil
}

func (s *Store) LoadConflict(id string) (*domain.Conflict, error) {
	if err := safeName(id); err != nil {
		return nil, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	path := filepath.Join(s.root, conflictDir, id+".json")
	var item domain.Conflict
	if err := readJSON(path, &item); err != nil {
		if os.IsNotExist(err) {
			return nil, domain.NewNotFoundError("冲突来源", id)
		}
		return nil, err
	}
	return &item, nil
}
