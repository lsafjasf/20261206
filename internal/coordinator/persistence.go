package coordinator

import (
	"fmt"
)

// persistLocked must be called with mu held. It bumps the version, snapshots
// the full state and hands it to the Store. Snapshot versioning is monotonic.
func (e *Engine) persistLocked() error {
	e.version++
	snap := e.snapshotLocked()
	if e.store != nil {
		if err := e.store.Save(snap); err != nil {
			e.version--
			return fmt.Errorf("persist version %d: %w", e.version+1, err)
		}
	}
	return nil
}

func (e *Engine) snapshotLocked() *Snapshot {
	snap := &Snapshot{
		Version:     e.version,
		WrittenAt:   e.clock.Now(),
		Tasks:       map[string]*Task{},
		Leases:      map[string]*Lease{},
		Blocks:      map[string]*BlockReason{},
		Resolutions: append([]Resolution{}, e.resolutions...),
	}
	for id, task := range e.tasks {
		snap.Tasks[id] = cloneTask(task)
	}
	for name, lease := range e.leases {
		cp := *lease
		snap.Leases[name] = &cp
	}
	for id, block := range e.blocks {
		cp := *block
		cp.HeldLeases = append([]string{}, block.HeldLeases...)
		snap.Blocks[id] = &cp
	}
	return snap
}

// Restore loads the newest persisted snapshot. In-flight tasks come back as
// interrupted and must resume explicitly from a safe checkpoint.
func (e *Engine) Restore() (*Snapshot, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	snap, err := e.store.Load()
	if err != nil {
		return nil, err
	}
	if snap == nil {
		return nil, nil
	}

	e.tasks = map[string]*Task{}
	e.leases = map[string]*Lease{}
	e.blocks = map[string]*BlockReason{}
	e.resolutions = append([]Resolution{}, snap.Resolutions...)
	e.version = snap.Version

	for id, task := range snap.Tasks {
		restored := cloneTask(task)
		switch restored.Status {
		case StatusRunning, StatusWaiting, StatusPending:
			restored.Status = StatusInterrupted
			restored.WaitingFor = ""
		}
		e.tasks[id] = restored
	}
	for name, lease := range snap.Leases {
		cp := *lease
		e.leases[name] = &cp
	}
	for id, block := range snap.Blocks {
		cp := *block
		e.blocks[id] = &cp
	}

	if err := e.persistLocked(); err != nil {
		return nil, err
	}
	return e.snapshotLocked(), nil
}

// Snapshot returns a deep copy of the current state for API serialization.
func (e *Engine) Snapshot() *Snapshot {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.snapshotLocked()
}

func (e *Engine) Task(id string) (*Task, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	task, ok := e.tasks[id]
	if !ok {
		return nil, fmt.Errorf("%w: task %s", ErrNotFound, id)
	}
	return cloneTask(task), nil
}

func (e *Engine) Blocks() []BlockReason {
	e.mu.RLock()
	defer e.mu.RUnlock()
	out := make([]BlockReason, 0, len(e.blocks))
	for _, block := range e.blocks {
		cp := *block
		cp.HeldLeases = append([]string{}, block.HeldLeases...)
		out = append(out, cp)
	}
	return out
}

func (e *Engine) Resolutions() []Resolution {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return append([]Resolution{}, e.resolutions...)
}
