package warmup

import "time"

// AccessRecord is one query's observed demand. RequestCount and
// AvgLatencyMS come from the local mock access feed.
type AccessRecord struct {
	Query          string  `json:"query"`
	Source         string  `json:"source"`
	RequestCount   int64   `json:"request_count"`
	AvgLatencyMS   float64 `json:"avg_latency_ms"`
	CacheableRatio float64 `json:"cacheable_ratio"`
}

// AccessSnapshot is the complete local mock input.
type AccessSnapshot struct {
	GeneratedAt  time.Time      `json:"generated_at"`
	WindowHours  float64        `json:"window_hours"`
	Source       string         `json:"source"`
	ModelVersion string         `json:"model_version"`
	Records      []AccessRecord `json:"records"`
}

// Candidate is a query after scoring and budget decisions are applied.
type Candidate struct {
	Query            string  `json:"query"`
	Source           string  `json:"source"`
	ModelVersion     string  `json:"model_version"`
	RequestCount     int64   `json:"request_count"`
	RequestsPerHour  float64 `json:"requests_per_hour"`
	AvgLatencyMS     float64 `json:"avg_latency_ms"`
	CacheableRatio   float64 `json:"cacheable_ratio"`
	EstimatedBenefit float64 `json:"estimated_benefit"`
	EstimatedCost    float64 `json:"estimated_cost"`
	ValuePerCost     float64 `json:"value_per_cost"`
	HighValue        bool    `json:"high_value"`
	Priority         int     `json:"priority"`
	Selected         bool    `json:"selected"`
	Cached           bool    `json:"cached"`
	Decision         string  `json:"decision"`
}

// WarmupPlan is the non-mutating view of a proposed warm-up batch.
type WarmupPlan struct {
	RunID              string       `json:"run_id"`
	ModelVersion       string       `json:"model_version"`
	Source             string       `json:"source"`
	Budget             float64      `json:"budget"`
	BudgetUnit         string       `json:"budget_unit"`
	LowBudget          bool         `json:"low_budget"`
	HighValueThreshold float64      `json:"high_value_threshold"`
	EstimatedBenefit   float64      `json:"estimated_benefit"`
	EstimatedCost      float64      `json:"estimated_cost"`
	RemainingBudget    float64      `json:"remaining_budget"`
	SelectedCount      int          `json:"selected_count"`
	CandidateCount     int          `json:"candidate_count"`
	StaleCacheEntries  []CacheEntry `json:"stale_cache_entries"`
	Queries            []Candidate  `json:"queries"`
}

// CacheEntry is one cached query tied to the model that produced it.
type CacheEntry struct {
	Query        string    `json:"query"`
	ModelVersion string    `json:"model_version"`
	WarmedAt     time.Time `json:"warmed_at"`
	Source       string    `json:"source"`
}

type cacheState struct {
	ModelVersion string       `json:"model_version"`
	Entries      []CacheEntry `json:"entries"`
	UpdatedAt    time.Time    `json:"updated_at"`
}

// ExecutionBatch is the persisted record of one warm-up execution.
type ExecutionBatch struct {
	RunID            string      `json:"run_id"`
	ModelVersion     string      `json:"model_version"`
	Budget           float64     `json:"budget"`
	BudgetUnit       string      `json:"budget_unit"`
	Source           string      `json:"source"`
	LowBudget        bool        `json:"low_budget"`
	EstimatedBenefit float64     `json:"estimated_benefit"`
	EstimatedCost    float64     `json:"estimated_cost"`
	Selected         []string    `json:"selected"`
	Skipped          []string    `json:"skipped"`
	Queries          []Candidate `json:"queries"`
	CreatedAt        time.Time   `json:"created_at"`
}

// EvictionBatch records cache entries invalidated before a run.
type EvictionBatch struct {
	RunID           string       `json:"run_id"`
	NewModelVersion string       `json:"new_model_version"`
	PreviousVersion string       `json:"previous_model_version"`
	Reason          string       `json:"reason"`
	Evicted         []CacheEntry `json:"evicted"`
	CreatedAt       time.Time    `json:"created_at"`
}

// ManualDecision is an operator's independently recorded selection.
type ManualDecision struct {
	RunID        string    `json:"run_id"`
	ModelVersion string    `json:"model_version"`
	Budget       float64   `json:"budget"`
	Selected     []string  `json:"selected"`
	Note         string    `json:"note,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
}

// AutomaticResult is the system-owned counterpart to a manual decision.
type AutomaticResult struct {
	RunID            string    `json:"run_id"`
	ModelVersion     string    `json:"model_version"`
	Budget           float64   `json:"budget"`
	Selected         []string  `json:"selected"`
	EstimatedBenefit float64   `json:"estimated_benefit"`
	EstimatedCost    float64   `json:"estimated_cost"`
	CreatedAt        time.Time `json:"created_at"`
}

// Reconciliation compares manual and automatic results for one run ID.
type Reconciliation struct {
	RunID              string    `json:"run_id"`
	Status             string    `json:"status"`
	Matched            bool      `json:"matched"`
	ManualCount        int       `json:"manual_count"`
	AutomaticCount     int       `json:"automatic_count"`
	Common             []string  `json:"common"`
	OnlyManual         []string  `json:"only_manual"`
	OnlyAutomatic      []string  `json:"only_automatic"`
	DifferenceCount    int       `json:"difference_count"`
	RangeStart         int       `json:"range_start"`
	RangeEnd           int       `json:"range_end"`
	BudgetDelta        float64   `json:"budget_delta"`
	ManualCreatedAt    time.Time `json:"manual_created_at"`
	AutomaticCreatedAt time.Time `json:"automatic_created_at"`
	CheckedAt          time.Time `json:"checked_at"`
}
