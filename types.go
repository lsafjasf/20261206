// Package vswitch implements a model/tool version switching service.
// It keeps per-step config snapshots, reviewable receipts that mark
// cross-version disabled actions, per-batch JSON persistence of the
// actual version, downgrade reasons and unfinished steps, checkpoint
// rollback on incompatibility, and a local mock that serves two
// streaming response profiles for side-by-side comparison.
package vswitch

import "time"

// StepStatus is the lifecycle state of a plan step.
type StepStatus string

const (
	StepPending  StepStatus = "pending"
	StepDone     StepStatus = "done"
	StepDisabled StepStatus = "disabled"
)

// Version describes a tool/model version and the capabilities it offers.
type Version struct {
	Name         string   `json:"name"`
	Capabilities []string `json:"capabilities"`
}

// Supports reports whether the version offers the given capability.
func (v Version) Supports(capability string) bool {
	for _, c := range v.Capabilities {
		if c == capability {
			return true
		}
	}
	return false
}

// Missing returns the required capabilities the version does not offer.
func (v Version) Missing(requires []string) []string {
	var missing []string
	for _, r := range requires {
		if !v.Supports(r) {
			missing = append(missing, r)
		}
	}
	return missing
}

// DefaultVersions returns the built-in two-version registry used by the
// server and the mock provider: v1 (legacy) and v2 (current).
func DefaultVersions() []Version {
	return []Version{
		{Name: "v1", Capabilities: []string{"stream"}},
		{Name: "v2", Capabilities: []string{"stream", "tools", "json-mode", "usage", "trace"}},
	}
}

// Step is one planned action. Config and PlannedWith are frozen at plan
// time and never rewritten after a version switch, so new-version
// capabilities are never retroactively assumed for an old plan.
type Step struct {
	ID          string            `json:"id"`
	Action      string            `json:"action"`
	Requires    []string          `json:"requires,omitempty"`
	Critical    bool              `json:"critical,omitempty"`
	Config      map[string]string `json:"config,omitempty"`
	PlannedWith string            `json:"planned_with"`
	Status      StepStatus        `json:"status"`
}

// Snapshot freezes a step's original config before execution.
type Snapshot struct {
	StepID  string            `json:"step_id"`
	Version string            `json:"version"`
	Config  map[string]string `json:"config"`
	Hash    string            `json:"hash"`
	TakenAt time.Time         `json:"taken_at"`
}

// Receipt is a reviewable record of one processing decision.
type Receipt struct {
	BatchID         string    `json:"batch_id"`
	StepID          string    `json:"step_id"`
	Seq             int       `json:"seq"`
	Version         string    `json:"version"` // actual version in effect
	Action          string    `json:"action"`
	Status          string    `json:"status"` // done | disabled | rolled_back
	DisabledActions []string  `json:"disabled_actions,omitempty"`
	Reason          string    `json:"reason,omitempty"`
	SnapshotHash    string    `json:"snapshot_hash,omitempty"`
	At              time.Time `json:"at"`
}

// Checkpoint captures the plan state after a completed step so an
// incompatible switch can roll back to the last known-good point.
type Checkpoint struct {
	StepIndex int       `json:"step_index"`
	Steps     []Step    `json:"steps"`
	TakenAt   time.Time `json:"taken_at"`
}

// Batch is the unit of persistence: one JSON file per batch holding the
// actual version, downgrade reasons and unfinished steps.
type Batch struct {
	ID               string       `json:"id"`
	Caller           string       `json:"caller"`
	RequestedVersion string       `json:"requested_version"`
	ActualVersion    string       `json:"actual_version"`
	DowngradeReasons []string     `json:"downgrade_reasons"`
	Steps            []Step       `json:"steps"`
	Snapshots        []Snapshot   `json:"snapshots"`
	Receipts         []Receipt    `json:"receipts"`
	Checkpoints      []Checkpoint `json:"checkpoints"`
	Unfinished       []string     `json:"unfinished_steps"`
	CreatedAt        time.Time    `json:"created_at"`
	UpdatedAt        time.Time    `json:"updated_at"`
}
