// Package demo wires the deterministic seed into one complete shadow run and
// writes the JSON artifacts used by the CLI and integration tests.
package demo

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"reviewgate/internal/gate"
	"reviewgate/internal/model"
	"reviewgate/internal/seed"
	"reviewgate/internal/store"
)

// Options controls the demo output directory and caller identity.
type Options struct {
	OutDir string
	Actor  string
	Role   string
	At     time.Time
}

// Paths lists the five written artifacts.
type Paths struct {
	ShadowRun   string
	Receipts    string
	ReviewQueue string
	Events      string
	Archive     string
}

// Result is the complete in-memory result of a demo run.
type Result struct {
	Run     model.ShadowRun
	Queue   model.ReviewQueue
	Archive model.Archive
	Access  model.Access
	Paths   Paths
}

// Run executes the two-version demo and writes all artifacts.
func Run(opts Options) (Result, error) {
	if opts.OutDir == "" {
		opts.OutDir = "artifacts"
	}
	if opts.Actor == "" {
		opts.Actor = "demo-local-mock"
	}
	if opts.Role == "" {
		opts.Role = "owner"
	}
	mode, err := store.ModeForRole(opts.Role)
	if err != nil {
		return Result{}, err
	}
	at := opts.At
	if at.IsZero() {
		at = time.Now().UTC()
	}
	data := seed.Demo()
	svc := gate.New(gate.Config{
		Rubric:      data.Rubric,
		Calibration: data.Calibration,
		Versions:    data.Versions,
		Samples:     data.Samples,
		Evaluator:   data.Evaluator,
		Now:         func() time.Time { return at },
	})

	run, queue, _, event, err := svc.ShadowRun("baseline-1", "candidate-1", opts.Actor)
	if err != nil {
		return Result{}, err
	}
	archive := svc.Archive(opts.Actor)
	paths := Paths{
		ShadowRun:   filepath.Join(opts.OutDir, "demo-shadow-run.json"),
		Receipts:    filepath.Join(opts.OutDir, "demo-receipts.jsonl"),
		ReviewQueue: filepath.Join(opts.OutDir, "demo-review-queue.json"),
		Events:      filepath.Join(opts.OutDir, "demo-events.jsonl"),
		Archive:     filepath.Join(opts.OutDir, "demo-archive.json"),
	}
	if err := os.MkdirAll(opts.OutDir, 0o755); err != nil {
		return Result{}, err
	}
	if err := store.WriteJSON(paths.ShadowRun, run, mode); err != nil {
		return Result{}, err
	}
	if err := writeReceipts(paths.Receipts, run.Receipts, mode); err != nil {
		return Result{}, err
	}
	if err := store.WriteJSON(paths.ReviewQueue, queue, mode); err != nil {
		return Result{}, err
	}
	if err := store.WriteJSONL(paths.Events, []any{event}, mode); err != nil {
		return Result{}, err
	}
	access, err := store.WriteArchive(paths.Archive, &archive, opts.Role)
	if err != nil {
		return Result{}, err
	}
	return Result{Run: run, Queue: queue, Archive: archive, Access: access, Paths: paths}, nil
}

func writeReceipts(path string, receipts []model.Receipt, mode os.FileMode) error {
	values := make([]any, 0, len(receipts))
	for _, receipt := range receipts {
		values = append(values, receipt)
	}
	if err := store.WriteJSONL(path, values, mode); err != nil {
		return fmt.Errorf("write receipts: %w", err)
	}
	return nil
}
