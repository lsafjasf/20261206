package batch

import "encoding/json"

// Status classifies the per-item outcome of a batch tool call.
type Status string

const (
	StatusPending  Status = "pending"
	StatusRunning  Status = "running"
	StatusSuccess  Status = "success"
	StatusRejected Status = "rejected" // tool refused the call, raw response kept
	StatusTimeout  Status = "timeout"  // confirmed never landed
	StatusUnknown  Status = "unknown"  // timed out client-side, may have landed
	StatusCanceled Status = "canceled" // never started
)

// Item is a single tool call addressed by its idempotency key.
type Item struct {
	Key  string          `json:"key"`
	Tool string          `json:"tool"`
	Args json.RawMessage `json:"args,omitempty"`
}

// Request is the acceptance payload for a batch.
type Request struct {
	BatchID  string `json:"batch_id"`
	CallerID string `json:"caller_id"`
	RunID    string `json:"run_id"`
	Items    []Item `json:"items"`
}

// ItemResult is the persisted per-key outcome.
type ItemResult struct {
	Key      string          `json:"key"`
	Tool     string          `json:"tool"`
	Args     json.RawMessage `json:"args,omitempty"`
	Status   Status          `json:"status"`
	Attempts int             `json:"attempts"`
	Evidence json.RawMessage `json:"evidence,omitempty"` // raw success body
	ErrRaw   json.RawMessage `json:"err_raw,omitempty"`  // raw error body
	Detail   string          `json:"detail,omitempty"`
}

// Checkpoint is the durable batch state; Version bumps on every retry.
type Checkpoint struct {
	BatchID   string                 `json:"batch_id"`
	CallerID  string                 `json:"caller_id"`
	RunID     string                 `json:"run_id"`
	RunIDs    []string               `json:"run_ids"` // every run id used, for reconciliation
	Version   int                    `json:"version"`
	Canceled  bool                   `json:"canceled"`
	Results   map[string]*ItemResult `json:"results"`
	UpdatedAt string                 `json:"updated_at"`
}

// Summary counts results per status for a checkpoint.
func (c *Checkpoint) Summary() map[Status]int {
	out := map[Status]int{}
	for _, r := range c.Results {
		out[r.Status]++
	}
	return out
}
