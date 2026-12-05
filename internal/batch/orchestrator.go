package batch

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"
)

var (
	ErrBatchExists   = errors.New("batch already exists")
	ErrBatchNotFound = errors.New("batch not found")
	ErrBatchRunning  = errors.New("batch is still running")
)

// Orchestrator executes batch tool calls against a tool endpoint with
// checkpointed, idempotent retry and cancel semantics.
type Orchestrator struct {
	Store       *Store
	ToolURL     string
	Client      *http.Client
	CallTimeout time.Duration
	Workers     int

	mu   sync.Mutex
	runs map[string]*runState
}

type runState struct {
	mu       sync.Mutex // guards cp and canceled
	cp       *Checkpoint
	canceled bool
	done     chan struct{}
}

func NewOrchestrator(store *Store, toolURL string) *Orchestrator {
	return &Orchestrator{
		Store:       store,
		ToolURL:     toolURL,
		Client:      &http.Client{},
		CallTimeout: 150 * time.Millisecond,
		Workers:     4,
		runs:        map[string]*runState{},
	}
}

// Submit accepts a new batch and starts execution in the background.
func (o *Orchestrator) Submit(req Request) (*Checkpoint, error) {
	if req.BatchID == "" || req.CallerID == "" || req.RunID == "" {
		return nil, errors.New("batch_id, caller_id and run_id are required")
	}
	if len(req.Items) == 0 {
		return nil, errors.New("items are required")
	}
	if o.Store.Exists(req.BatchID) {
		return nil, ErrBatchExists
	}
	cp := &Checkpoint{
		BatchID: req.BatchID, CallerID: req.CallerID, RunID: req.RunID,
		RunIDs: []string{req.RunID}, Version: 1,
		Results: map[string]*ItemResult{},
	}
	for _, it := range req.Items {
		if it.Key == "" {
			return nil, errors.New("every item needs an idempotency key")
		}
		if _, dup := cp.Results[it.Key]; dup {
			return nil, fmt.Errorf("duplicate idempotency key %q", it.Key)
		}
		cp.Results[it.Key] = &ItemResult{Key: it.Key, Tool: it.Tool, Args: it.Args, Status: StatusPending}
	}
	if err := o.Store.SaveCheckpoint(cp); err != nil {
		return nil, err
	}
	st := &runState{cp: cp, done: make(chan struct{})}
	o.mu.Lock()
	o.runs[cp.BatchID] = st
	o.mu.Unlock()
	snap := snapshot(cp) // before workers can mutate
	go o.run(st, req.Items)
	return snap, nil
}

// Retry re-executes only non-successful items of a finished batch.
// Successful items are served from stored evidence and never re-invoked.
func (o *Orchestrator) Retry(batchID string) (*Checkpoint, error) {
	cp, err := o.Store.LoadCheckpoint(batchID)
	if err != nil {
		if IsNotExist(err) {
			return nil, ErrBatchNotFound
		}
		return nil, err
	}
	o.mu.Lock()
	if _, running := o.runs[batchID]; running {
		o.mu.Unlock()
		return nil, ErrBatchRunning
	}
	o.mu.Unlock()

	cp.Version++
	cp.RunID = fmt.Sprintf("%s/v%d", cp.RunID, cp.Version)
	cp.RunIDs = append(cp.RunIDs, cp.RunID)
	cp.Canceled = false

	var redo []Item
	rst := &runState{cp: cp} // reconciles during retry need no live run
	for _, r := range cp.Results {
		switch r.Status {
		case StatusSuccess:
			continue // never duplicate a success
		case StatusUnknown:
			o.reconcile(rst, r) // settle unknowns before deciding
			if r.Status == StatusSuccess {
				continue
			}
			fallthrough
		case StatusRejected, StatusTimeout, StatusCanceled:
			r.Status = StatusPending
			r.Detail = ""
			redo = append(redo, Item{Key: r.Key, Tool: r.Tool, Args: r.Args})
		}
	}
	if err := o.Store.SaveCheckpoint(cp); err != nil {
		return nil, err
	}
	st := &runState{cp: cp, done: make(chan struct{})}
	o.mu.Lock()
	o.runs[batchID] = st
	o.mu.Unlock()
	snap := snapshot(cp) // before workers can mutate
	go o.run(st, redo)
	return snap, nil
}

// snapshot deep-copies a checkpoint so callers never observe live mutation.
func snapshot(cp *Checkpoint) *Checkpoint {
	data, err := json.Marshal(cp)
	if err != nil {
		return cp
	}
	var out Checkpoint
	if err := json.Unmarshal(data, &out); err != nil {
		return cp
	}
	return &out
}

// Cancel stops items that have not started yet; in-flight calls finish.
func (o *Orchestrator) Cancel(batchID string) error {
	o.mu.Lock()
	st, running := o.runs[batchID]
	o.mu.Unlock()

	if running {
		st.mu.Lock()
		st.canceled = true
		st.cp.Canceled = true
		err := o.Store.SaveCheckpoint(st.cp)
		st.mu.Unlock()
		return err
	}

	cp, err := o.Store.LoadCheckpoint(batchID)
	if err != nil {
		if IsNotExist(err) {
			return ErrBatchNotFound
		}
		return err
	}
	cp.Canceled = true
	return o.Store.SaveCheckpoint(cp)
}

// Wait blocks until the batch's current run finishes.
func (o *Orchestrator) Wait(batchID string) {
	o.mu.Lock()
	st, ok := o.runs[batchID]
	o.mu.Unlock()
	if ok {
		<-st.done
	}
}

// Checkpoint returns the persisted state of a batch.
func (o *Orchestrator) Checkpoint(batchID string) (*Checkpoint, error) {
	cp, err := o.Store.LoadCheckpoint(batchID)
	if err != nil {
		if IsNotExist(err) {
			return nil, ErrBatchNotFound
		}
		return nil, err
	}
	return cp, nil
}
