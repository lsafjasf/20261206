package warmup

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

const (
	batchesFile   = "batches.json"
	evictionsFile = "evictions.json"
	manualFile    = "manual-decisions.json"
	automaticFile = "automatic-results.json"
	stateFile     = "cache-state.json"
	reconcileFile = "reconciliations.json"
)

// Store owns all warm-up state and audit files. It is safe for concurrent use
// within one process.
type Store struct {
	dir string
	mu  sync.Mutex
	now func() time.Time
}

// NewStore creates the data directory when needed.
func NewStore(dir string) (*Store, error) {
	if dir == "" {
		return nil, fmt.Errorf("data directory is required")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("create data directory: %w", err)
	}
	return &Store{dir: dir, now: time.Now}, nil
}

// File returns the absolute location of a persisted audit file.
func (s *Store) File(name string) string {
	return filepath.Join(s.dir, name)
}

// Plan builds a read-only plan from the latest persisted cache state.
func (s *Store) Plan(snapshot AccessSnapshot, modelVersion string, budget float64, runID string) (WarmupPlan, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	state, err := s.loadState()
	if err != nil {
		return WarmupPlan{}, err
	}
	return BuildPlan(snapshot, modelVersion, budget, state, runID), nil
}

// Execute invalidates stale model-version entries, applies the budgeted plan,
// and persists both execution and eviction records.
func (s *Store) Execute(snapshot AccessSnapshot, modelVersion string, budget float64, runID string) (WarmupPlan, ExecutionBatch, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensureRunIDAvailable(runID); err != nil {
		return WarmupPlan{}, ExecutionBatch{}, err
	}
	state, err := s.loadState()
	if err != nil {
		return WarmupPlan{}, ExecutionBatch{}, err
	}
	now := s.now().UTC()
	plan := BuildPlan(snapshot, modelVersion, budget, state, runID)

	stale := plan.StaleCacheEntries
	if len(stale) > 0 {
		eviction := EvictionBatch{
			RunID:           runID,
			NewModelVersion: modelVersion,
			PreviousVersion: state.ModelVersion,
			Reason:          "model_version_changed",
			Evicted:         stale,
			CreatedAt:       now,
		}
		evictions, err := loadList[EvictionBatch](s.File(evictionsFile))
		if err != nil {
			return WarmupPlan{}, ExecutionBatch{}, err
		}
		evictions = append(evictions, eviction)
		if err := writeJSONAtomic(s.File(evictionsFile), evictions); err != nil {
			return WarmupPlan{}, ExecutionBatch{}, err
		}
	}

	retained := make([]CacheEntry, 0, len(state.Entries))
	for _, entry := range state.Entries {
		if entry.ModelVersion == modelVersion {
			retained = append(retained, entry)
		}
	}
	selected := make([]string, 0, plan.SelectedCount)
	skipped := make([]string, 0)
	for _, candidate := range plan.Queries {
		switch {
		case candidate.Selected:
			selected = append(selected, candidate.Query)
			retained = append(retained, CacheEntry{
				Query:        candidate.Query,
				ModelVersion: modelVersion,
				WarmedAt:     now,
				Source:       candidate.Source,
			})
		case !candidate.Cached:
			skipped = append(skipped, candidate.Query)
		}
	}
	sort.Slice(retained, func(i, j int) bool { return retained[i].Query < retained[j].Query })
	newState := cacheState{ModelVersion: modelVersion, Entries: retained, UpdatedAt: now}
	if err := writeJSONAtomic(s.File(stateFile), newState); err != nil {
		return WarmupPlan{}, ExecutionBatch{}, err
	}

	batch := ExecutionBatch{
		RunID:            runID,
		ModelVersion:     modelVersion,
		Budget:           budget,
		BudgetUnit:       budgetUnit,
		Source:           snapshot.Source,
		LowBudget:        plan.LowBudget,
		EstimatedBenefit: plan.EstimatedBenefit,
		EstimatedCost:    plan.EstimatedCost,
		Selected:         selected,
		Skipped:          skipped,
		Queries:          plan.Queries,
		CreatedAt:        now,
	}
	batches, err := loadList[ExecutionBatch](s.File(batchesFile))
	if err != nil {
		return WarmupPlan{}, ExecutionBatch{}, err
	}
	batches = append(batches, batch)
	if err := writeJSONAtomic(s.File(batchesFile), batches); err != nil {
		return WarmupPlan{}, ExecutionBatch{}, err
	}

	automatic := AutomaticResult{
		RunID:            runID,
		ModelVersion:     modelVersion,
		Budget:           budget,
		Selected:         append([]string(nil), selected...),
		EstimatedBenefit: plan.EstimatedBenefit,
		EstimatedCost:    plan.EstimatedCost,
		CreatedAt:        now,
	}
	if err := appendList(s.File(automaticFile), automatic); err != nil {
		return WarmupPlan{}, ExecutionBatch{}, err
	}
	return plan, batch, nil
}

func (s *Store) ensureRunIDAvailable(runID string) error {
	batches, err := loadList[ExecutionBatch](s.File(batchesFile))
	if err != nil {
		return err
	}
	for _, batch := range batches {
		if batch.RunID == runID {
			return fmt.Errorf("run_id %q already has an execution batch", runID)
		}
	}
	return nil
}

func (s *Store) loadState() (cacheState, error) {
	var state cacheState
	err := readJSONFile(s.File(stateFile), &state)
	if os.IsNotExist(err) {
		return cacheState{}, nil
	}
	return state, err
}

// Batches returns persisted execution batches in creation order.
func (s *Store) Batches() ([]ExecutionBatch, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return loadList[ExecutionBatch](s.File(batchesFile))
}

// Evictions returns persisted eviction batches in creation order.
func (s *Store) Evictions() ([]EvictionBatch, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return loadList[EvictionBatch](s.File(evictionsFile))
}

// State returns the currently retained cache entries.
func (s *Store) State() (cacheState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loadState()
}

func readJSONFile(path string, target any) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(raw, target); err != nil {
		return fmt.Errorf("decode %s: %w", path, err)
	}
	return nil
}

func writeJSONAtomic(path string, value any) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	temp, err := os.CreateTemp(dir, ".json-*")
	if err != nil {
		return err
	}
	tempName := temp.Name()
	defer os.Remove(tempName)

	encoder := json.NewEncoder(temp)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(value); err != nil {
		temp.Close()
		return fmt.Errorf("encode %s: %w", path, err)
	}
	if err := temp.Sync(); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tempName, 0o644); err != nil {
		return err
	}
	return os.Rename(tempName, path)
}

func loadList[T any](path string) ([]T, error) {
	var list []T
	err := readJSONFile(path, &list)
	if os.IsNotExist(err) {
		return []T{}, nil
	}
	if err != nil {
		return nil, err
	}
	if list == nil {
		list = []T{}
	}
	return list, nil
}

func appendList[T any](path string, value T) error {
	list, err := loadList[T](path)
	if err != nil {
		return err
	}
	list = append(list, value)
	return writeJSONAtomic(path, list)
}
