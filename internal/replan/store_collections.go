package replan

import (
	"path/filepath"
	"time"
)

// AddLock stores a manual lock.
func (s *Store) AddLock(l Lock) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Locks = append(s.Locks, l)
	return s.save("locks.json", s.Locks)
}

// UpdateLock replaces a lock by id.
func (s *Store) UpdateLock(l Lock) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.Locks {
		if s.Locks[i].ID == l.ID {
			s.Locks[i] = l
			return s.save("locks.json", s.Locks)
		}
	}
	s.Locks = append(s.Locks, l)
	return s.save("locks.json", s.Locks)
}

// LocksFor returns all lock records of a run.
func (s *Store) LocksFor(runID string) []Lock {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Lock
	for _, l := range s.Locks {
		if l.RunID == runID {
			out = append(out, l)
		}
	}
	return out
}

// ActiveLocks returns the active manual locks of a run, keyed by step id.
func (s *Store) ActiveLocks(runID string) map[string]Lock {
	out := map[string]Lock{}
	for _, l := range s.LocksFor(runID) {
		if l.Active {
			out[l.StepID] = l // repeated locks for the same step collapse here
		}
	}
	return out
}

// AddRollback stores a rollback point.
func (s *Store) AddRollback(r RollbackPoint) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Rollbacks = append(s.Rollbacks, r)
	return s.save("rollbacks.json", s.Rollbacks)
}

// UpdateRollback replaces a rollback point by id.
func (s *Store) UpdateRollback(r RollbackPoint) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.Rollbacks {
		if s.Rollbacks[i].ID == r.ID {
			s.Rollbacks[i] = r
			return s.save("rollbacks.json", s.Rollbacks)
		}
	}
	s.Rollbacks = append(s.Rollbacks, r)
	return s.save("rollbacks.json", s.Rollbacks)
}

// RollbacksFor returns all rollback points of a run.
func (s *Store) RollbacksFor(runID string) []RollbackPoint {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []RollbackPoint
	for _, r := range s.Rollbacks {
		if r.RunID == runID {
			out = append(out, r)
		}
	}
	return out
}

// AddSnapshot stores a consolidated snapshot and writes its standalone JSON
// file under snapshots/<id>.json.
func (s *Store) AddSnapshot(snap Snapshot) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Snapshots = append(s.Snapshots, snap)
	if err := s.save("snapshots.json", s.Snapshots); err != nil {
		return err
	}
	return s.save(filepath.Join("snapshots", snap.ID+".json"), snap)
}

// SnapshotsFor returns all snapshots of a run, oldest first.
func (s *Store) SnapshotsFor(runID string) []Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Snapshot
	for _, sn := range s.Snapshots {
		if sn.RunID == runID {
			out = append(out, sn)
		}
	}
	return out
}

// SnapshotByID returns a snapshot by id.
func (s *Store) SnapshotByID(id string) (Snapshot, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, sn := range s.Snapshots {
		if sn.ID == id {
			return sn, true
		}
	}
	return Snapshot{}, false
}

// AddEvidence appends an evidence record.
func (s *Store) AddEvidence(e Evidence) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Evidence = append(s.Evidence, e)
	return s.save("evidence.json", s.Evidence)
}

// EvidenceFor returns evidence records of a run.
func (s *Store) EvidenceFor(runID string) []Evidence {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Evidence
	for _, e := range s.Evidence {
		if e.RunID == runID {
			out = append(out, e)
		}
	}
	return out
}

// AddSideEffect stores a side-effect ledger entry.
func (s *Store) AddSideEffect(e SideEffect) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.SideEffects = append(s.SideEffects, e)
	return s.save("sideeffects.json", s.SideEffects)
}

// UpdateSideEffect replaces a side-effect entry by id.
func (s *Store) UpdateSideEffect(e SideEffect) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.SideEffects {
		if s.SideEffects[i].ID == e.ID {
			s.SideEffects[i] = e
			return s.save("sideeffects.json", s.SideEffects)
		}
	}
	s.SideEffects = append(s.SideEffects, e)
	return s.save("sideeffects.json", s.SideEffects)
}

// SideEffectsFor returns side effects of a run.
func (s *Store) SideEffectsFor(runID string) []SideEffect {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []SideEffect
	for _, e := range s.SideEffects {
		if e.RunID == runID {
			out = append(out, e)
		}
	}
	return out
}

// AppendAudit adds an audit entry.
func (s *Store) AppendAudit(a AuditEntry) error {
	if a.At.IsZero() {
		a.At = time.Now()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Audit = append(s.Audit, a)
	return s.save("audit.json", s.Audit)
}

// AuditLog returns all audit entries.
func (s *Store) AuditLog() []AuditEntry {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]AuditEntry(nil), s.Audit...)
}
