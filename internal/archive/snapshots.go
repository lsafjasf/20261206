package archive

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"time"

	"regionpolicy/internal/domain"
)

type snapshotIndex struct {
	UpdatedAt time.Time             `json:"updatedAt"`
	Snapshots []domain.SnapshotMeta `json:"snapshots"`
}

func snapshotMeta(snapshot *domain.Snapshot) domain.SnapshotMeta {
	return domain.SnapshotMeta{
		ID:                snapshot.ID,
		CreatedAt:         snapshot.CreatedAt,
		Kind:              snapshot.Kind,
		PolicyID:          snapshot.PolicyID,
		Regions:           append([]string(nil), snapshot.Regions...),
		Date:              snapshot.Date,
		Status:            snapshot.Status,
		Validity:          snapshot.Validity,
		MatchedVersionIDs: append([]string(nil), snapshot.MatchedVersionIDs...),
		Recheck:           snapshot.Recheck,
	}
}

func (s *Store) SaveSnapshot(snapshot *domain.Snapshot) error {
	if snapshot == nil || snapshot.ID == "" {
		return domain.NewValidationError("快照缺少 ID")
	}
	if err := safeName(snapshot.ID); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	filePath := filepath.Join(s.root, snapshotDir, snapshot.ID+".json")
	if err := atomicWriteJSON(filePath, snapshot); err != nil {
		return err
	}

	indexPath := filepath.Join(s.root, snapshotIndexPath)
	index := snapshotIndex{UpdatedAt: nowTimestamp(), Snapshots: make([]domain.SnapshotMeta, 0)}
	if data, err := os.ReadFile(indexPath); err == nil {
		_ = json.Unmarshal(data, &index)
	}
	meta := snapshotMeta(snapshot)
	replaced := false
	for i := range index.Snapshots {
		if index.Snapshots[i].ID == meta.ID {
			index.Snapshots[i] = meta
			replaced = true
			break
		}
	}
	if !replaced {
		index.Snapshots = append(index.Snapshots, meta)
	}
	sort.SliceStable(index.Snapshots, func(i, j int) bool {
		return index.Snapshots[i].CreatedAt.Before(index.Snapshots[j].CreatedAt)
	})
	return atomicWriteJSON(indexPath, index)
}

func (s *Store) ListSnapshotMetas() ([]domain.SnapshotMeta, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	indexPath := filepath.Join(s.root, snapshotIndexPath)
	if data, err := os.ReadFile(indexPath); err == nil {
		var index snapshotIndex
		if err := json.Unmarshal(data, &index); err != nil {
			return nil, err
		}
		return append([]domain.SnapshotMeta(nil), index.Snapshots...), nil
	}
	return s.scanSnapshotMetasLocked()
}

func (s *Store) scanSnapshotMetasLocked() ([]domain.SnapshotMeta, error) {
	directory := filepath.Join(s.root, snapshotDir)
	entries, err := os.ReadDir(directory)
	if err != nil {
		if os.IsNotExist(err) {
			return []domain.SnapshotMeta{}, nil
		}
		return nil, err
	}
	metas := make([]domain.SnapshotMeta, 0)
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".json" || entry.Name() == "index.json" {
			continue
		}
		var snapshot domain.Snapshot
		if err := readJSON(filepath.Join(directory, entry.Name()), &snapshot); err != nil {
			return nil, err
		}
		metas = append(metas, snapshotMeta(&snapshot))
	}
	sort.SliceStable(metas, func(i, j int) bool { return metas[i].CreatedAt.Before(metas[j].CreatedAt) })
	return metas, nil
}

func (s *Store) LoadSnapshot(id string) (*domain.Snapshot, error) {
	if err := safeName(id); err != nil {
		return nil, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	path := filepath.Join(s.root, snapshotDir, id+".json")
	var snapshot domain.Snapshot
	if err := readJSON(path, &snapshot); err != nil {
		if os.IsNotExist(err) {
			return nil, domain.NewNotFoundError("查询快照", id)
		}
		return nil, err
	}
	return &snapshot, nil
}
