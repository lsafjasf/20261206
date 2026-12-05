package prov

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"time"
)

var (
	ErrVersionConflict = errors.New("artifact version already bound to different content")
	ErrUnknownArtifact = errors.New("unknown artifact version")
	ErrTaskDependency  = errors.New("active task depends on artifact")
)

// Service implements the provenance domain logic over a Store.
type Service struct {
	st *Store
}

func NewService(st *Store) *Service { return &Service{st: st} }

// RegisterArtifact records content under (id, version). Re-registering the
// same version with identical content is a no-op; different content under an
// existing version is rejected so old references are never silently rebound.
func (s *Service) RegisterArtifact(id string, version int, content []byte) (Artifact, error) {
	sum := sha256.Sum256(content)
	hash := hex.EncodeToString(sum[:])

	s.st.mu.Lock()
	defer s.st.mu.Unlock()

	versions := s.st.Artifacts[id]
	if versions == nil {
		versions = map[int]Artifact{}
		s.st.Artifacts[id] = versions
	}
	if existing, ok := versions[version]; ok {
		if existing.SHA256 != hash {
			return Artifact{}, fmt.Errorf("%w: %s v%d", ErrVersionConflict, id, version)
		}
		return existing, nil
	}
	a := Artifact{ID: id, Version: version, SHA256: hash, Size: int64(len(content)), CreatedAt: time.Now().UTC()}
	versions[version] = a

	if prev, ok := latestBefore(versions, version); ok {
		s.st.Relations = append(s.st.Relations, VersionRelation{
			ArtifactID: id, From: prev, To: version, Kind: "supersedes", Explicit: true,
		})
	}
	return a, s.st.save()
}

func latestBefore(versions map[int]Artifact, v int) (int, bool) {
	best, ok := -1, false
	for n := range versions {
		if n < v && n > best {
			best, ok = n, true
		}
	}
	return best, ok
}

// RecordExecution stores an execution record. Every referenced artifact
// version must exist; refs are pinned exactly as given and never rewritten
// to a newer version.
func (s *Service) RecordExecution(taskID string, refs []ArtifactRef, ev *Evidence) (Execution, error) {
	s.st.mu.Lock()
	defer s.st.mu.Unlock()
	for _, r := range refs {
		if _, ok := s.st.Artifacts[r.ArtifactID][r.Version]; !ok {
			return Execution{}, fmt.Errorf("%w: %s v%d", ErrUnknownArtifact, r.ArtifactID, r.Version)
		}
	}
	ex := Execution{ID: s.st.nextID("exec"), TaskID: taskID, Refs: refs, Evidence: ev, CreatedAt: time.Now().UTC()}
	s.st.Executions[ex.ID] = ex
	return ex, s.st.save()
}

// RegisterTask tracks an active task and its intermediate dependencies.
func (s *Service) RegisterTask(t Task) error {
	s.st.mu.Lock()
	defer s.st.mu.Unlock()
	s.st.Tasks[t.ID] = t
	return s.st.save()
}

// DeleteArtifact removes an intermediate artifact version, but only when no
// active task depends on it.
func (s *Service) DeleteArtifact(id string, version int) error {
	s.st.mu.Lock()
	defer s.st.mu.Unlock()
	if _, ok := s.st.Artifacts[id][version]; !ok {
		return fmt.Errorf("%w: %s v%d", ErrUnknownArtifact, id, version)
	}
	for _, t := range s.st.Tasks {
		if !t.Active {
			continue
		}
		for _, dep := range t.DependsOn {
			if dep.ArtifactID == id && dep.Version == version {
				return fmt.Errorf("%w: task %s", ErrTaskDependency, t.ID)
			}
		}
	}
	delete(s.st.Artifacts[id], version)
	if len(s.st.Artifacts[id]) == 0 {
		delete(s.st.Artifacts, id)
	}
	return s.st.save()
}

// Replay re-executes a recorded execution against the given sample content.
// Identical content under a different version still yields a fresh receipt.
func (s *Service) Replay(execID string, artifactID string, version int, content []byte) (Receipt, error) {
	s.st.mu.Lock()
	defer s.st.mu.Unlock()
	if _, ok := s.st.Executions[execID]; !ok {
		return Receipt{}, fmt.Errorf("unknown execution %s", execID)
	}
	sum := sha256.Sum256(content)
	r := Receipt{
		ID:         s.st.nextID("rcpt"),
		ArtifactID: artifactID,
		Version:    version,
		SHA256:     hex.EncodeToString(sum[:]),
		ReplayOf:   execID,
		IssuedAt:   time.Now().UTC(),
	}
	s.st.Receipts = append(s.st.Receipts, r)
	s.st.Relations = append(s.st.Relations, VersionRelation{
		ArtifactID: artifactID, From: version - 1, To: version, Kind: "replay", Explicit: true,
	})
	return r, s.st.save()
}

// MissingEvidence scans executions for refs without run evidence or pointing
// at unknown versions, and persists the report as JSON.
func (s *Service) MissingEvidence() ([]MissingEvidence, error) {
	s.st.mu.Lock()
	var out []MissingEvidence
	for _, ex := range s.st.Executions {
		for _, r := range ex.Refs {
			if _, ok := s.st.Artifacts[r.ArtifactID][r.Version]; !ok {
				out = append(out, MissingEvidence{ex.ID, r.ArtifactID, r.Version, "reference targets unknown artifact version"})
			} else if ex.Evidence == nil {
				out = append(out, MissingEvidence{ex.ID, r.ArtifactID, r.Version, "execution has no run evidence"})
			}
		}
	}
	s.st.mu.Unlock()
	sort.Slice(out, func(i, j int) bool { return out[i].ExecutionID < out[j].ExecutionID })
	if err := s.st.WriteReport("missing_evidence.json", out); err != nil {
		return nil, err
	}
	return out, nil
}

// RelationsReport persists the version-relation graph as JSON.
func (s *Service) RelationsReport() ([]VersionRelation, error) {
	s.st.mu.Lock()
	rels := append([]VersionRelation(nil), s.st.Relations...)
	s.st.mu.Unlock()
	if err := s.st.WriteReport("version_relations.json", rels); err != nil {
		return nil, err
	}
	return rels, nil
}

// Snapshot captures the current graph and persists it as a JSON file.
func (s *Service) Snapshot() (Snapshot, error) {
	s.st.mu.Lock()
	snap := Snapshot{ID: s.st.nextID("snap"), CreatedAt: time.Now().UTC(), Relations: append([]VersionRelation(nil), s.st.Relations...)}
	for _, versions := range s.st.Artifacts {
		for _, a := range versions {
			snap.Artifacts = append(snap.Artifacts, a)
		}
	}
	for _, ex := range s.st.Executions {
		snap.Executions = append(snap.Executions, ex)
	}
	s.st.Snapshots = append(s.st.Snapshots, snap)
	err := s.st.save()
	s.st.mu.Unlock()
	if err != nil {
		return Snapshot{}, err
	}
	sort.Slice(snap.Artifacts, func(i, j int) bool {
		if snap.Artifacts[i].ID != snap.Artifacts[j].ID {
			return snap.Artifacts[i].ID < snap.Artifacts[j].ID
		}
		return snap.Artifacts[i].Version < snap.Artifacts[j].Version
	})
	return snap, s.st.WriteReport("snapshot_"+snap.ID+".json", snap)
}

// Graph returns the unified provenance graph: artifact versions, executions,
// and the edges between them.
func (s *Service) Graph() map[string]any {
	s.st.mu.Lock()
	defer s.st.mu.Unlock()
	type edge struct {
		From string `json:"from"`
		To   string `json:"to"`
		Kind string `json:"kind"`
	}
	var nodes, edges []any
	for _, versions := range s.st.Artifacts {
		for _, a := range versions {
			nodes = append(nodes, map[string]any{"id": fmt.Sprintf("artifact:%s@%d", a.ID, a.Version), "kind": "artifact", "sha256": a.SHA256})
		}
	}
	for _, ex := range s.st.Executions {
		exNode := "execution:" + ex.ID
		nodes = append(nodes, map[string]any{"id": exNode, "kind": "execution", "taskId": ex.TaskID, "hasEvidence": ex.Evidence != nil})
		for _, r := range ex.Refs {
			aNode := fmt.Sprintf("artifact:%s@%d", r.ArtifactID, r.Version)
			if r.Role == "output" {
				edges = append(edges, edge{exNode, aNode, "produced"})
			} else {
				edges = append(edges, edge{aNode, exNode, "consumed"})
			}
		}
	}
	for _, rel := range s.st.Relations {
		edges = append(edges, edge{
			fmt.Sprintf("artifact:%s@%d", rel.ArtifactID, rel.From),
			fmt.Sprintf("artifact:%s@%d", rel.ArtifactID, rel.To),
			rel.Kind,
		})
	}
	return map[string]any{"nodes": nodes, "edges": edges}
}
