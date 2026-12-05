package replan

import (
	"context"
	"sync"
	"time"
)

// Approval is issued immediately before a gateway dispatch.
type Approval struct {
	ID          string    `json:"id"`
	RunID       string    `json:"run_id"`
	StepID      string    `json:"step_id"`
	PlanVersion string    `json:"plan_version"`
	Kind        StepKind  `json:"kind"`
	Scope       string    `json:"scope"`
	IssuedAt    time.Time `json:"issued_at"`
}

// Result is a tool response for a dispatched step.
type Result struct {
	StepID      string `json:"step_id"`
	PlanVersion string `json:"plan_version"`
	Output      string `json:"output"`
	OK          bool   `json:"ok"`
	Error       string `json:"error,omitempty"`
}

// Gateway dispatches a step action to a (mock) tool backend.
type Gateway interface {
	Dispatch(ctx context.Context, approval Approval, step Step) (Result, error)
}

// Compensator can undo a recorded side effect (rollback).
type Compensator interface {
	Compensate(ctx context.Context, effect SideEffect) error
}

// MockGateway returns canned responses and records calls and compensations.
// It is the local mock tool backend used by the service and tests.
type MockGateway struct {
	mu            sync.Mutex
	Responses     map[string]string
	Failures      map[string]string
	Calls         []string
	Compensations []string
	OnDispatch    func(step Step)
}

// NewMockGateway returns a ready-to-use mock gateway.
func NewMockGateway() *MockGateway {
	return &MockGateway{Responses: map[string]string{}, Failures: map[string]string{}}
}

func (g *MockGateway) Dispatch(_ context.Context, a Approval, s Step) (Result, error) {
	g.mu.Lock()
	g.Calls = append(g.Calls, s.ID)
	hook := g.OnDispatch
	g.mu.Unlock()
	if hook != nil {
		hook(s)
	}
	if msg, ok := g.Failures[s.ID]; ok {
		return Result{StepID: s.ID, PlanVersion: a.PlanVersion, OK: false, Error: msg}, nil
	}
	out := g.Responses[s.ID]
	if out == "" {
		out = "mock:" + s.ID + ":ok"
	}
	return Result{StepID: s.ID, PlanVersion: a.PlanVersion, Output: out, OK: true}, nil
}

// Compensate records the inverse action for a side effect.
func (g *MockGateway) Compensate(_ context.Context, se SideEffect) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.Compensations = append(g.Compensations, se.ID+":"+se.StepID)
	return nil
}

// CallsSnapshot returns a copy of dispatched step ids.
func (g *MockGateway) CallsSnapshot() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]string(nil), g.Calls...)
}

// CompensationSnapshot returns a copy of compensated effect references.
func (g *MockGateway) CompensationSnapshot() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]string(nil), g.Compensations...)
}

// ScriptedGateway is a deterministic mock for the conflicting-plan scenario:
// a configured step blocks inside Dispatch until Release is called, letting a
// goal revision land while the write side effect is in flight.
type ScriptedGateway struct {
	mu            sync.Mutex
	Calls         []string
	Compensated   []string
	Holds         map[string]chan struct{}
	Results       map[string]Result
	Entered       chan string
	compensateErr error
}

// NewScriptedGateway creates a scripted gateway with an Entered signal.
func NewScriptedGateway() *ScriptedGateway {
	return &ScriptedGateway{
		Holds:   map[string]chan struct{}{},
		Results: map[string]Result{},
		Entered: make(chan string, 64),
	}
}

// Hold installs a release gate for stepID and returns the gate channel.
func (g *ScriptedGateway) Hold(stepID string) chan struct{} {
	ch := make(chan struct{})
	g.mu.Lock()
	g.Holds[stepID] = ch
	g.mu.Unlock()
	return ch
}

// Release opens the hold for stepID.
func (g *ScriptedGateway) Release(stepID string) {
	g.mu.Lock()
	ch := g.Holds[stepID]
	delete(g.Holds, stepID)
	g.mu.Unlock()
	if ch != nil {
		close(ch)
	}
}

// ReleaseAll opens every installed hold.
func (g *ScriptedGateway) ReleaseAll() {
	g.mu.Lock()
	chs := make([]chan struct{}, 0, len(g.Holds))
	for id, ch := range g.Holds {
		chs = append(chs, ch)
		delete(g.Holds, id)
		_ = id
	}
	g.mu.Unlock()
	for _, ch := range chs {
		close(ch)
	}
}

// Dispatch records the call, signals entry, honors the hold, then returns.
func (g *ScriptedGateway) Dispatch(ctx context.Context, a Approval, s Step) (Result, error) {
	g.mu.Lock()
	g.Calls = append(g.Calls, s.ID)
	hold := g.Holds[s.ID]
	res := g.Results[s.ID]
	g.mu.Unlock()
	select {
	case g.Entered <- s.ID:
	default:
	}
	if hold != nil {
		select {
		case <-hold:
		case <-ctx.Done():
			return Result{StepID: s.ID, PlanVersion: a.PlanVersion}, ctx.Err()
		}
	}
	if res.StepID == "" {
		res = Result{Output: "scripted:" + s.ID + ":ok", OK: true}
	}
	res.StepID = s.ID
	res.PlanVersion = a.PlanVersion
	return res, nil
}

// Compensate records the rollback of an in-flight/applied side effect.
func (g *ScriptedGateway) Compensate(_ context.Context, se SideEffect) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.Compensated = append(g.Compensated, se.ID+":"+se.StepID)
	return g.compensateErr
}

// CallsSnapshot returns dispatched step ids.
func (g *ScriptedGateway) CallsSnapshot() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]string(nil), g.Calls...)
}

// CompensatedSnapshot returns compensated references.
func (g *ScriptedGateway) CompensatedSnapshot() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]string(nil), g.Compensated...)
}

// CallCount returns how many times a step was dispatched.
func (g *ScriptedGateway) CallCount(stepID string) int {
	g.mu.Lock()
	defer g.mu.Unlock()
	n := 0
	for _, c := range g.Calls {
		if c == stepID {
			n++
		}
	}
	return n
}
