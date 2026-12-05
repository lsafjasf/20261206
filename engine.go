package vswitch

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"time"
)

// ErrNoPendingSteps is returned by RunNext when no step is left to run.
var ErrNoPendingSteps = errors.New("no pending steps")

// ErrRolledBack wraps run errors that triggered a checkpoint rollback.
var ErrRolledBack = errors.New("rolled back to last checkpoint")

// Registry holds the known tool/model versions.
type Registry struct {
	versions map[string]Version
}

// NewRegistry builds a registry from a version list.
func NewRegistry(vs []Version) (*Registry, error) {
	r := &Registry{versions: map[string]Version{}}
	for _, v := range vs {
		if v.Name == "" {
			return nil, errors.New("version name required")
		}
		r.versions[v.Name] = v
	}
	return r, nil
}

// Get returns a version by name.
func (r *Registry) Get(name string) (Version, bool) {
	v, ok := r.versions[name]
	return v, ok
}

// Engine executes plan batches and manages version switches.
type Engine struct {
	reg   *Registry
	store *Store
	now   func() time.Time
}

// NewEngine wires an engine to a registry and a store.
func NewEngine(reg *Registry, store *Store) *Engine {
	return &Engine{reg: reg, store: store, now: time.Now}
}

// NewBatch freezes every step's original config into a snapshot and
// disables, at plan time, steps the planned version cannot serve.
func (e *Engine) NewBatch(caller, version string, steps []Step) (*Batch, error) {
	v, ok := e.reg.Get(version)
	if !ok {
		return nil, fmt.Errorf("unknown version %q", version)
	}
	now := e.now()
	b := &Batch{
		ID:               newID("batch"),
		Caller:           caller,
		RequestedVersion: version,
		ActualVersion:    version,
		DowngradeReasons: []string{},
		Unfinished:       []string{},
		CreatedAt:        now,
		UpdatedAt:        now,
	}
	for i := range steps {
		st := steps[i]
		if st.ID == "" {
			st.ID = fmt.Sprintf("s%d", i+1)
		}
		st.PlannedWith = version
		st.Status = StepPending
		b.Snapshots = append(b.Snapshots, Snapshot{
			StepID:  st.ID,
			Version: version,
			Config:  cloneMap(st.Config),
			Hash:    hashConfig(st.Config),
			TakenAt: now,
		})
		if missing := v.Missing(st.Requires); len(missing) > 0 {
			st.Status = StepDisabled
			b.addReceipt(Receipt{
				StepID:          st.ID,
				Version:         version,
				Action:          st.Action,
				Status:          string(StepDisabled),
				DisabledActions: []string{st.Action},
				Reason:          fmt.Sprintf("planned under %s: missing capabilities %v (cross-version disabled)", version, missing),
				At:              now,
			})
		}
		b.Steps = append(b.Steps, st)
	}
	if err := e.persist(b); err != nil {
		return nil, err
	}
	return b, nil
}

// RunNext executes the next pending step against the actual version.
// A non-critical incompatible step is disabled with a receipt; a
// critical incompatible step rolls the batch back to the last checkpoint.
func (e *Engine) RunNext(batchID string) (*Receipt, error) {
	b, err := e.store.LoadBatch(batchID)
	if err != nil {
		return nil, err
	}
	v, _ := e.reg.Get(b.ActualVersion)
	for i := range b.Steps {
		st := &b.Steps[i]
		if st.Status != StepPending {
			continue
		}
		if missing := v.Missing(st.Requires); len(missing) > 0 {
			reason := fmt.Sprintf("version %s lacks capabilities %v", v.Name, missing)
			if st.Critical {
				if err := e.rollbackLocked(b, reason); err != nil {
					return nil, fmt.Errorf("step %s incompatible (%s): %w", st.ID, reason, err)
				}
				if err := e.persist(b); err != nil {
					return nil, err
				}
				return nil, fmt.Errorf("%w: step %s incompatible: %s", ErrRolledBack, st.ID, reason)
			}
			st.Status = StepDisabled
			b.DowngradeReasons = appendUnique(b.DowngradeReasons, fmt.Sprintf("step %s: %s", st.ID, reason))
			rec := b.addReceipt(Receipt{
				StepID:          st.ID,
				Version:         v.Name,
				Action:          st.Action,
				Status:          string(StepDisabled),
				DisabledActions: []string{st.Action},
				Reason:          reason + " (cross-version disabled)",
				At:              e.now(),
			})
			return rec, e.persist(b)
		}
		snap := findSnapshot(b, st.ID)
		if snap == nil || hashConfig(st.Config) != snap.Hash {
			return nil, fmt.Errorf("step %s config diverged from snapshot; refusing to apply new-version assumptions to an old plan", st.ID)
		}
		st.Status = StepDone
		rec := b.addReceipt(Receipt{
			StepID:       st.ID,
			Version:      v.Name,
			Action:       st.Action,
			Status:       string(StepDone),
			SnapshotHash: snap.Hash,
			At:           e.now(),
		})
		b.Checkpoints = append(b.Checkpoints, Checkpoint{
			StepIndex: i,
			Steps:     cloneSteps(b.Steps),
			TakenAt:   e.now(),
		})
		return rec, e.persist(b)
	}
	return nil, ErrNoPendingSteps
}

// RunAll runs pending steps until none remain or a rollback occurs.
func (e *Engine) RunAll(batchID string) ([]*Receipt, error) {
	var out []*Receipt
	for {
		rec, err := e.RunNext(batchID)
		if errors.Is(err, ErrNoPendingSteps) {
			return out, nil
		}
		if err != nil {
			return out, err
		}
		out = append(out, rec)
	}
}

// SwitchVersion moves the batch to the target version. Pending steps the
// target cannot serve are disabled with receipts and downgrade reasons;
// critical ones are left pending so the rollback decision happens at run
// time. Steps keep PlannedWith and their frozen configs: an upgrade never
// re-enables plan-time disabled steps, because new-version capabilities
// must not be assumed for an old plan.
func (e *Engine) SwitchVersion(batchID, target, reason string) (*Batch, error) {
	b, err := e.store.LoadBatch(batchID)
	if err != nil {
		return nil, err
	}
	tv, ok := e.reg.Get(target)
	if !ok {
		return nil, fmt.Errorf("unknown version %q", target)
	}
	old := b.ActualVersion
	b.RequestedVersion = target
	b.ActualVersion = target
	if reason != "" {
		b.DowngradeReasons = appendUnique(b.DowngradeReasons,
			fmt.Sprintf("switch %s -> %s: %s", old, target, reason))
	}
	for i := range b.Steps {
		st := &b.Steps[i]
		if st.Status != StepPending || st.Critical {
			continue
		}
		if missing := tv.Missing(st.Requires); len(missing) > 0 {
			st.Status = StepDisabled
			why := fmt.Sprintf("cross-version disabled on switch %s -> %s: missing capabilities %v", old, target, missing)
			b.DowngradeReasons = appendUnique(b.DowngradeReasons, fmt.Sprintf("step %s: %s", st.ID, why))
			b.addReceipt(Receipt{
				StepID:          st.ID,
				Version:         target,
				Action:          st.Action,
				Status:          string(StepDisabled),
				DisabledActions: []string{st.Action},
				Reason:          why,
				At:              e.now(),
			})
		}
	}
	if err := e.persist(b); err != nil {
		return nil, err
	}
	return b, nil
}

// Rollback restores the batch to its last checkpoint.
func (e *Engine) Rollback(batchID, reason string) (*Batch, error) {
	b, err := e.store.LoadBatch(batchID)
	if err != nil {
		return nil, err
	}
	if err := e.rollbackLocked(b, reason); err != nil {
		return nil, err
	}
	if err := e.persist(b); err != nil {
		return nil, err
	}
	return b, nil
}

func (e *Engine) rollbackLocked(b *Batch, reason string) error {
	if len(b.Checkpoints) == 0 {
		return errors.New("no checkpoint available")
	}
	cp := b.Checkpoints[len(b.Checkpoints)-1]
	b.Steps = cloneSteps(cp.Steps)
	why := fmt.Sprintf("rollback to checkpoint at step index %d: %s", cp.StepIndex, reason)
	b.DowngradeReasons = appendUnique(b.DowngradeReasons, why)
	b.addReceipt(Receipt{
		StepID:  fmt.Sprintf("checkpoint@%d", cp.StepIndex),
		Version: b.ActualVersion,
		Action:  "rollback",
		Status:  "rolled_back",
		Reason:  why,
		At:      e.now(),
	})
	return nil
}

func (e *Engine) persist(b *Batch) error {
	b.Unfinished = computeUnfinished(b.Steps)
	b.UpdatedAt = e.now()
	return e.store.SaveBatch(b)
}

func (b *Batch) addReceipt(r Receipt) *Receipt {
	r.BatchID = b.ID
	r.Seq = len(b.Receipts) + 1
	b.Receipts = append(b.Receipts, r)
	return &b.Receipts[len(b.Receipts)-1]
}

func computeUnfinished(steps []Step) []string {
	out := []string{}
	for _, s := range steps {
		if s.Status == StepPending {
			out = append(out, s.ID)
		}
	}
	return out
}

func findSnapshot(b *Batch, stepID string) *Snapshot {
	for i := range b.Snapshots {
		if b.Snapshots[i].StepID == stepID {
			return &b.Snapshots[i]
		}
	}
	return nil
}

func hashConfig(config map[string]string) string {
	keys := make([]string, 0, len(config))
	for k := range config {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	h := sha256.New()
	for _, k := range keys {
		h.Write([]byte(k))
		h.Write([]byte{0})
		h.Write([]byte(config[k]))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}

func cloneMap(in map[string]string) map[string]string {
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func cloneSteps(in []Step) []Step {
	out := make([]Step, len(in))
	for i, s := range in {
		s.Config = cloneMap(s.Config)
		s.Requires = append([]string(nil), s.Requires...)
		out[i] = s
	}
	return out
}

func appendUnique(list []string, item string) []string {
	for _, x := range list {
		if x == item {
			return list
		}
	}
	return append(list, item)
}

func newID(prefix string) string {
	buf := make([]byte, 6)
	if _, err := rand.Read(buf); err != nil {
		panic(err)
	}
	return prefix + "-" + hex.EncodeToString(buf)
}
