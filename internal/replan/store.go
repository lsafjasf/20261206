package replan

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// Store persists all service state as JSON files under a data directory.
// Every write is atomic (temp file + rename).
type Store struct {
	mu  sync.Mutex
	dir string
	seq int64

	Runs        []Run           `json:"-"`
	PlanRecords []Plan          `json:"-"`
	Locks       []Lock          `json:"-"`
	Rollbacks   []RollbackPoint `json:"-"`
	Snapshots   []Snapshot      `json:"-"`
	Evidence    []Evidence      `json:"-"`
	SideEffects []SideEffect    `json:"-"`
	Audit       []AuditEntry    `json:"-"`
	checkpoints map[string]Checkpoint
}

// OpenStore opens (or initializes) the JSON file store.
func OpenStore(dir string) (*Store, error) {
	if err := os.MkdirAll(filepath.Join(dir, "checkpoints"), 0o755); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Join(dir, "snapshots"), 0o755); err != nil {
		return nil, err
	}
	s := &Store{dir: dir, checkpoints: map[string]Checkpoint{}}
	load := func(name string, v any) error {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if len(data) == 0 {
			return nil
		}
		return json.Unmarshal(data, v)
	}
	var meta struct {
		Seq int64 `json:"seq"`
	}
	if err := load("meta.json", &meta); err != nil {
		return nil, fmt.Errorf("meta.json: %w", err)
	}
	s.seq = meta.Seq
	if err := load("runs.json", &s.Runs); err != nil {
		return nil, fmt.Errorf("runs.json: %w", err)
	}
	if err := load("plans.json", &s.PlanRecords); err != nil {
		return nil, fmt.Errorf("plans.json: %w", err)
	}
	if err := load("locks.json", &s.Locks); err != nil {
		return nil, fmt.Errorf("locks.json: %w", err)
	}
	if err := load("rollbacks.json", &s.Rollbacks); err != nil {
		return nil, fmt.Errorf("rollbacks.json: %w", err)
	}
	if err := load("snapshots.json", &s.Snapshots); err != nil {
		return nil, fmt.Errorf("snapshots.json: %w", err)
	}
	if err := load("evidence.json", &s.Evidence); err != nil {
		return nil, fmt.Errorf("evidence.json: %w", err)
	}
	if err := load("sideeffects.json", &s.SideEffects); err != nil {
		return nil, fmt.Errorf("sideeffects.json: %w", err)
	}
	if err := load("audit.json", &s.Audit); err != nil {
		return nil, fmt.Errorf("audit.json: %w", err)
	}
	entries, _ := os.ReadDir(filepath.Join(dir, "checkpoints"))
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".json" {
			continue
		}
		var cp Checkpoint
		data, err := os.ReadFile(filepath.Join(dir, "checkpoints", e.Name()))
		if err != nil {
			return nil, err
		}
		if err := json.Unmarshal(data, &cp); err != nil {
			return nil, fmt.Errorf("checkpoints/%s: %w", e.Name(), err)
		}
		if cp.Nodes == nil {
			cp.Nodes = map[string]NodeRecord{}
		}
		s.checkpoints[cp.RunID] = cp
	}
	return s, nil
}

// save atomically writes a JSON document. Callers must hold s.mu.
func (s *Store) save(name string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp := filepath.Join(s.dir, name+".tmp")
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(s.dir, name))
}

// saveLocked persists the monotonic id counter. Callers must hold s.mu.
func (s *Store) saveMetaLocked() error {
	return s.save("meta.json", map[string]int64{"seq": s.seq})
}

// NextID returns a process-unique, restart-stable id with the given prefix.
func (s *Store) NextID(prefix string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seq++
	_ = s.saveMetaLocked()
	return fmt.Sprintf("%s-%06d", prefix, s.seq)
}

// Dir returns the data directory.
func (s *Store) Dir() string { return s.dir }

// PutRun inserts or replaces a run.
func (s *Store) PutRun(r Run) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.Runs {
		if s.Runs[i].ID == r.ID {
			s.Runs[i] = r
			return s.save("runs.json", s.Runs)
		}
	}
	s.Runs = append(s.Runs, r)
	return s.save("runs.json", s.Runs)
}

// GetRun returns a run.
func (s *Store) GetRun(id string) (Run, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.Runs {
		if r.ID == id {
			return r, true
		}
	}
	return Run{}, false
}

// PutPlan appends an immutable plan version.
func (s *Store) PutPlan(p Plan) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.PlanRecords {
		if s.PlanRecords[i].ID == p.ID {
			s.PlanRecords[i] = p
			return s.save("plans.json", s.PlanRecords)
		}
	}
	s.PlanRecords = append(s.PlanRecords, p)
	return s.save("plans.json", s.PlanRecords)
}

// Plans returns all plan versions of a run, oldest first.
func (s *Store) Plans(runID string) []Plan {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Plan
	for _, p := range s.PlanRecords {
		if p.RunID == runID {
			out = append(out, p)
		}
	}
	return out
}

// LatestPlan returns the newest plan version of a run.
func (s *Store) LatestPlan(runID string) (Plan, bool) {
	ps := s.Plans(runID)
	if len(ps) == 0 {
		return Plan{}, false
	}
	return ps[len(ps)-1], true
}

// SaveCheckpoint persists a per-run checkpoint atomically.
func (s *Store) SaveCheckpoint(cp Checkpoint) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if cp.Nodes == nil {
		cp.Nodes = map[string]NodeRecord{}
	}
	for id, rec := range cp.Nodes {
		if rec.StepID == "" {
			rec.StepID = id
			cp.Nodes[id] = rec
		}
	}
	s.checkpoints[cp.RunID] = cp
	data, err := json.MarshalIndent(cp, "", "  ")
	if err != nil {
		return err
	}
	tmp := filepath.Join(s.dir, "checkpoints", cp.RunID+".json.tmp")
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(s.dir, "checkpoints", cp.RunID+".json"))
}

// LoadCheckpoint returns the checkpoint for a run (empty if absent).
func (s *Store) LoadCheckpoint(runID string) Checkpoint {
	s.mu.Lock()
	defer s.mu.Unlock()
	if cp, ok := s.checkpoints[runID]; ok {
		return cp
	}
	return Checkpoint{RunID: runID, Nodes: map[string]NodeRecord{}}
}
