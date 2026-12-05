package domain

import "time"

// StepStatus is the lifecycle state of one plan step.
type StepStatus string

const (
	StepPending             StepStatus = "pending"
	StepRunning             StepStatus = "running"
	StepCompleted           StepStatus = "completed"
	StepFailed              StepStatus = "failed"
	StepNeedsReconfirmation StepStatus = "needs_reconfirmation"
)

// Reconfirmation records why a step is no longer trusted after a capability
// change. ChangeID lets approval clear precisely the related reasons.
type Reconfirmation struct {
	ChangeID string    `json:"change_id"`
	Reason   string    `json:"reason"`
	MarkedAt time.Time `json:"marked_at"`
}

// StepResult is the retained output of an executed step. CapabilityDigests
// preserve the exact runtime resources that produced the old result.
type StepResult struct {
	Output            string            `json:"output"`
	Caller            string            `json:"caller"`
	CapabilityDigests map[string]string `json:"capability_digests"`
	ExecutedAt        time.Time         `json:"executed_at"`
}

// Clone returns a detached copy for batch old-result storage.
func (r StepResult) Clone() StepResult {
	out := r
	if r.CapabilityDigests != nil {
		out.CapabilityDigests = make(map[string]string, len(r.CapabilityDigests))
		for key, value := range r.CapabilityDigests {
			out.CapabilityDigests[key] = value
		}
	}
	return out
}

// Step is one side-effecting action in a plan.
type Step struct {
	ID                   string           `json:"id"`
	Title                string           `json:"title"`
	Action               string           `json:"action"`
	RequiredCapabilities []string         `json:"required_capabilities"`
	Status               StepStatus       `json:"status"`
	NeedsReconfirmation  bool             `json:"needs_reconfirmation"`
	Reconfirmation       []Reconfirmation `json:"reconfirmation,omitempty"`
	PreviousStatus       StepStatus       `json:"previous_status,omitempty"`
	Result               *StepResult      `json:"result,omitempty"`
	CreatedAt            time.Time        `json:"created_at"`
	UpdatedAt            time.Time        `json:"updated_at"`
}

// HasReconfirmation reports whether the step still depends on an unresolved
// capability change.
func (s Step) HasReconfirmation() bool {
	return s.NeedsReconfirmation && len(s.Reconfirmation) > 0
}

// Plan is an in-flight execution plan created by a caller.
type Plan struct {
	ID        string    `json:"id"`
	Caller    string    `json:"caller"`
	Name      string    `json:"name,omitempty"`
	Status    string    `json:"status"`
	Steps     []Step    `json:"steps"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// ReconfirmationStepIDs returns the steps that must be manually re-checked
// before the plan can write again.
func (p Plan) ReconfirmationStepIDs() []string {
	ids := make([]string, 0, len(p.Steps))
	for _, step := range p.Steps {
		if step.HasReconfirmation() {
			ids = append(ids, step.ID)
		}
	}
	return ids
}

// Clone deep-copies a plan for state persistence and safe query snapshots.
func (p Plan) Clone() Plan {
	out := p
	out.Steps = make([]Step, len(p.Steps))
	for i, step := range p.Steps {
		out.Steps[i] = step
		out.Steps[i].RequiredCapabilities = append([]string(nil), step.RequiredCapabilities...)
		out.Steps[i].Reconfirmation = append([]Reconfirmation(nil), step.Reconfirmation...)
		if step.Result != nil {
			result := step.Result.Clone()
			out.Steps[i].Result = &result
		}
	}
	return out
}

// Failure retains a rejected caller request or a failed mock operation.
type Failure struct {
	At           time.Time `json:"at"`
	Caller       string    `json:"caller"`
	Operation    string    `json:"operation"`
	Status       string    `json:"status"`
	Error        string    `json:"error"`
	PlanID       string    `json:"plan_id,omitempty"`
	StepID       string    `json:"step_id,omitempty"`
	CapabilityID string    `json:"capability_id,omitempty"`
}
