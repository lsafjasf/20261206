// Package trace records ordered, structured processing steps so every
// retrieval or snapshot result can be reproduced and audited.
package trace

import (
	"encoding/json"
	"io"
	"os"
	"sync"
	"time"
)

// Step is one pipeline stage record.
type Step struct {
	TraceID string         `json:"trace_id,omitempty"`
	Seq     int            `json:"seq"`
	Stage   string         `json:"stage"`
	At      string         `json:"at"`
	Action  string         `json:"action"`
	Count   int            `json:"count,omitempty"`
	Detail  map[string]any `json:"detail,omitempty"`
}

// Tracer collects steps in memory and optionally mirrors them as JSONL.
type Tracer struct {
	mu      sync.Mutex
	traceID string
	steps   []Step
	writer  io.Writer
	now     func() time.Time
}

// New creates a tracer with the given trace id.
func New(traceID string) *Tracer {
	return &Tracer{traceID: traceID, now: time.Now}
}

// WithJSONL appends every step as one JSON line to w.
func (t *Tracer) WithJSONL(w io.Writer) *Tracer {
	t.writer = w
	return t
}

// TraceID returns the trace identifier.
func (t *Tracer) TraceID() string { return t.traceID }

// Add records a stage step. Detail may be nil.
func (t *Tracer) Add(stage, action string, count int, detail map[string]any) Step {
	t.mu.Lock()
	defer t.mu.Unlock()
	step := Step{
		TraceID: t.traceID,
		Seq:     len(t.steps) + 1,
		Stage:   stage,
		At:      t.now().Format(time.RFC3339),
		Action:  action,
		Count:   count,
		Detail:  detail,
	}
	t.steps = append(t.steps, step)
	if t.writer != nil {
		enc := json.NewEncoder(t.writer)
		_ = enc.Encode(step)
	}
	return step
}

// Steps returns a copy of recorded steps.
func (t *Tracer) Steps() []Step {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]Step, len(t.steps))
	copy(out, t.steps)
	return out
}

// WriteJSONLFile creates/truncates path and writes all steps as JSONL. It is
// used by the CLI pipeline to leave an artifact trace file.
func (t *Tracer) WriteJSONLFile(path string) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	for _, s := range t.Steps() {
		raw, err := json.Marshal(s)
		if err != nil {
			return err
		}
		if _, err := f.Write(append(raw, '\n')); err != nil {
			return err
		}
	}
	return nil
}
