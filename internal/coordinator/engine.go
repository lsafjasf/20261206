package coordinator

import (
	"errors"
	"fmt"
	"sync"
	"time"

	"deadlockctl/internal/waitgraph"
)

var (
	ErrNotFound      = errors.New("not found")
	ErrAlreadyExists = errors.New("already exists")
	ErrIllegalResume = errors.New("resume allowed only from a safe checkpoint")
)

// Clock abstracts time so mock scenarios are deterministic.
type Clock interface {
	Now() time.Time
}

type realClock struct{}

func (realClock) Now() time.Time { return time.Now().UTC() }

// Store persists versioned snapshots.
type Store interface {
	Save(snap *Snapshot) error
	Load() (*Snapshot, error)
	Path(version int) string
}

// Engine serializes lease/block mutations and persists every state version.
type Engine struct {
	mu          sync.RWMutex
	tasks       map[string]*Task
	leases      map[string]*Lease
	blocks      map[string]*BlockReason
	resolutions []Resolution
	version     int
	store       Store
	clock       Clock
	seq         int
}

func New(store Store) *Engine {
	return &Engine{
		tasks:  map[string]*Task{},
		leases: map[string]*Lease{},
		blocks: map[string]*BlockReason{},
		store:  store,
		clock:  realClock{},
	}
}

func NewWithClock(store Store, clock Clock) *Engine {
	e := New(store)
	e.clock = clock
	return e
}

func (e *Engine) Version() int {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.version
}

func (e *Engine) nextID(prefix string) string {
	e.seq++
	return fmt.Sprintf("%s-%d-%d", prefix, e.clock.Now().UnixNano(), e.seq)
}

// RegisterTask creates a task with its caller provenance and processing state.
func (e *Engine) RegisterTask(id string, caller Caller, detail string) (*Task, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if _, ok := e.tasks[id]; ok {
		return nil, fmt.Errorf("%w: task %s", ErrAlreadyExists, id)
	}
	now := e.clock.Now()
	task := &Task{
		ID:         id,
		Caller:     caller,
		Status:     StatusPending,
		HeldLeases: []string{},
		CreatedAt:  now,
		UpdatedAt:  now,
		Detail:     detail,
	}
	e.tasks[id] = task
	if err := e.persistLocked(); err != nil {
		delete(e.tasks, id)
		return nil, err
	}
	return cloneTask(task), nil
}

// AddCheckpoint records a resume point; safe=false checkpoints cannot resume.
func (e *Engine) AddCheckpoint(taskID string, safe bool, detail string) (*Checkpoint, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	task, ok := e.tasks[taskID]
	if !ok {
		return nil, fmt.Errorf("%w: task %s", ErrNotFound, taskID)
	}
	cp := Checkpoint{
		ID:        e.nextID("cp"),
		TaskID:    taskID,
		Safe:      safe,
		CreatedAt: e.clock.Now(),
		Detail:    detail,
	}
	task.Checkpoints = append(task.Checkpoints, cp)
	if safe {
		task.LastCheckpointID = cp.ID
	}
	task.UpdatedAt = e.clock.Now()
	if err := e.persistLocked(); err != nil {
		task.Checkpoints = task.Checkpoints[:len(task.Checkpoints)-1]
		return nil, err
	}
	return &cp, nil
}

// Analyze builds the wait graph and runs cycle detection without mutating state.
func (e *Engine) Analyze() waitgraph.Report {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.analyzeLocked()
}

func (e *Engine) analyzeLocked() waitgraph.Report {
	var edges []waitgraph.Edge
	for _, block := range e.blocks {
		edges = append(edges, waitgraph.Edge{
			Task:   block.TaskID,
			Target: block.WaitsFor,
			Held:   append([]string{}, block.HeldLeases...),
			Reason: block.Reason,
		})
	}
	nodes := map[string]waitgraph.NodeInfo{}
	for id, task := range e.tasks {
		nodes[id] = waitgraph.NodeInfo{
			TaskID:        id,
			HeldLeases:    append([]string{}, task.HeldLeases...),
			HasCheckpoint: task.LastCheckpointID != "",
			CheckpointID:  task.LastCheckpointID,
			Waiters:       e.directWaitersLocked(id),
			Downstream:    e.downstreamLocked(id),
		}
	}
	return waitgraph.Analyze(edges, nodes)
}

func (e *Engine) directWaitersLocked(target string) int {
	count := 0
	for _, block := range e.blocks {
		if block.WaitsFor == target {
			count++
		}
	}
	return count
}

// downstreamLocked counts tasks transitively waiting on target via wait edges.
func (e *Engine) downstreamLocked(target string) int {
	reverse := map[string][]string{}
	for _, block := range e.blocks {
		reverse[block.WaitsFor] = append(reverse[block.WaitsFor], block.TaskID)
	}
	seen := map[string]bool{}
	queue := append([]string{}, reverse[target]...)
	for len(queue) > 0 {
		node := queue[0]
		queue = queue[1:]
		if seen[node] {
			continue
		}
		seen[node] = true
		queue = append(queue, reverse[node]...)
	}
	return len(seen)
}

func cloneTask(t *Task) *Task {
	cp := *t
	cp.HeldLeases = append([]string{}, t.HeldLeases...)
	cp.Checkpoints = append([]Checkpoint{}, t.Checkpoints...)
	return &cp
}
