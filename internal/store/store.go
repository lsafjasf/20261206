// Package store persists experiment state to JSON files on disk. Writes are
// atomic (temp file + rename) and guarded by a mutex so concurrent service
// handlers cannot corrupt the documents.
package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"

	"abquality/internal/experiment"
)

var ErrNotFound = errors.New("experiment not found")

// Store is a file-backed JSON repository of experiment states plus explicit
// assignment (grouping) and stop-reason documents.
type Store struct {
	root   string
	mu     sync.Mutex
	loaded map[string]*experiment.ExperimentState
}

func New(root string) (*Store, error) {
	if err := os.MkdirAll(filepath.Join(root, "experiments"), 0o755); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Join(root, "assignments"), 0o755); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Join(root, "stops"), 0o755); err != nil {
		return nil, err
	}
	return &Store{root: root, loaded: map[string]*experiment.ExperimentState{}}, nil
}

func (s *Store) statePath(id string) string {
	return filepath.Join(s.root, "experiments", id+".json")
}

func (s *Store) assignmentPath(id string, epoch int) string {
	return filepath.Join(s.root, "assignments", fmt.Sprintf("%s-epoch%d.json", id, epoch))
}

func (s *Store) stopPath(id string, epoch int) string {
	return filepath.Join(s.root, "stops", fmt.Sprintf("%s-epoch%d.json", id, epoch))
}

func writeJSON(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func readJSON(path string, v any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, v)
}

// Create persists a brand-new experiment state.
func (s *Store) Create(st *experiment.ExperimentState) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := os.Stat(s.statePath(st.Spec.ID)); err == nil {
		return fmt.Errorf("experiment %q already exists", st.Spec.ID)
	}
	if err := s.persistLocked(st); err != nil {
		return err
	}
	cp := *st
	s.loaded[st.Spec.ID] = &cp
	return nil
}

// Load reads one experiment state.
func (s *Store) Load(id string) (*experiment.ExperimentState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if cached, ok := s.loaded[id]; ok {
		cp := *cached
		return &cp, nil
	}
	var st experiment.ExperimentState
	if err := readJSON(s.statePath(id), &st); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("%w: %s", ErrNotFound, id)
		}
		return nil, err
	}
	if err := s.replayJournalLocked(id, &st); err != nil {
		return nil, err
	}
	s.loaded[id] = &st
	cp := st
	return &cp, nil
}

// replayJournalLocked appends journaled observations/failures that have not
// yet been folded into the snapshot. The snapshot stores the already-folded
// counts via journal offsets recorded in the file name; here the simple and
// safe approach is to de-duplicate by observation timestamp+subject.
func (s *Store) replayJournalLocked(id string, st *experiment.ExperimentState) error {
	journal := filepath.Join(s.root, "experiments", id+"-journal.ndjson")
	f, err := os.Open(journal)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	defer f.Close()

	seenObs := map[string]bool{}
	for _, o := range st.Observations {
		seenObs[journalKey(o.SubjectID, o.At.String())] = true
	}
	seenFail := map[string]bool{}
	for _, fr := range st.Failures {
		seenFail[fr.ID] = true
	}

	dec := json.NewDecoder(f)
	for dec.More() {
		var entry struct {
			Kind        string                   `json:"kind"`
			Observation experiment.Observation   `json:"observation"`
			Failure     experiment.FailureRecord `json:"failure"`
		}
		if err := dec.Decode(&entry); err != nil {
			return err
		}
		switch entry.Kind {
		case "observation":
			key := journalKey(entry.Observation.SubjectID, entry.Observation.At.String())
			if !seenObs[key] {
				seenObs[key] = true
				st.Observations = append(st.Observations, entry.Observation)
			}
		case "failure":
			if !seenFail[entry.Failure.ID] {
				seenFail[entry.Failure.ID] = true
				st.Failures = append(st.Failures, entry.Failure)
			}
		}
	}
	return nil
}

func journalKey(subject, at string) string { return subject + "|" + at }

// Save writes the full state and refreshes the explicit grouping/stop files.
func (s *Store) Save(st *experiment.ExperimentState) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.persistLocked(st); err != nil {
		return err
	}
	cp := *st
	s.loaded[st.Spec.ID] = &cp
	return nil
}

// AppendIngest persists the state after a single ingestion. Observations are
// journaled to a per-experiment NDJSON file so high-volume ingestion stays
// linear; the full snapshot is rewritten only for lifecycle changes.
func (s *Store) AppendIngest(st *experiment.ExperimentState, obs experiment.Observation, fail *experiment.FailureRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	journal := filepath.Join(s.root, "experiments", st.Spec.ID+"-journal.ndjson")
	f, err := os.OpenFile(journal, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	enc := json.NewEncoder(f)
	if fail != nil {
		if err := enc.Encode(map[string]any{"kind": "failure", "failure": fail}); err != nil {
			return err
		}
	} else {
		if err := enc.Encode(map[string]any{"kind": "observation", "observation": obs}); err != nil {
			return err
		}
	}
	// The engine mutates its own working copy; publish it as the canonical
	// cached state after the durable journal write succeeds.
	cp := *st
	s.loaded[st.Spec.ID] = &cp
	// Buckets are deterministic (FNV over epoch+experiment+subject), so the
	// assignment document is only refreshed on lifecycle saves; high-volume
	// ingestion stays a single append-only journal write.
	return nil
}

func (s *Store) persistLocked(st *experiment.ExperimentState) error {
	if err := writeJSON(s.statePath(st.Spec.ID), st); err != nil {
		return err
	}
	// The snapshot now contains every observation/failure, so the journal is
	// truncated to avoid re-replaying folded events after a restart.
	journal := filepath.Join(s.root, "experiments", st.Spec.ID+"-journal.ndjson")
	if err := os.WriteFile(journal, []byte{}, 0o644); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	// One grouping JSON per epoch, including retired (post-rollback) buckets.
	docs := append([]experiment.AssignmentDoc{}, st.Retired...)
	if st.Current != nil {
		docs = append(docs, *st.Current)
	}
	for i := range docs {
		if err := writeJSON(s.assignmentPath(st.Spec.ID, docs[i].Epoch), docs[i]); err != nil {
			return err
		}
	}
	// One stop-reason JSON per stopping event.
	for _, doc := range st.StopHistory {
		if err := writeJSON(s.stopPath(st.Spec.ID, doc.Epoch), doc); err != nil {
			return err
		}
	}
	return nil
}

// List returns the IDs of all persisted experiments, sorted.
func (s *Store) List() ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entries, err := os.ReadDir(filepath.Join(s.root, "experiments"))
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(entries))
	for _, e := range entries {
		if filepath.Ext(e.Name()) == ".json" {
			ids = append(ids, e.Name()[:len(e.Name())-len(".json")])
		}
	}
	sort.Strings(ids)
	return ids, nil
}
