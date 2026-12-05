package domain

import "time"

type Operator string

const (
	OpEquals   Operator = "eq"
	OpIn       Operator = "in"
	OpContains Operator = "contains"
	OpPrefix   Operator = "prefix"
	OpGTE      Operator = "gte"
	OpLTE      Operator = "lte"
	OpBetween  Operator = "between"
	OpExists   Operator = "exists"
)

type Condition struct {
	ID       string   `json:"id"`
	Field    string   `json:"field"`
	Operator Operator `json:"operator"`
	Values   []string `json:"values"`
	Broad    bool     `json:"broad,omitempty"`
	Note     string   `json:"note,omitempty"`
}

type BroadCondition struct {
	Fingerprint string   `json:"fingerprint"`
	FilterID    string   `json:"filter_id"`
	Field       string   `json:"field"`
	Operator    Operator `json:"operator"`
	Values      []string `json:"values,omitempty"`
	Reasons     []string `json:"reasons"`
	Source      string   `json:"source"`
}

type Confirmation struct {
	Fingerprint string    `json:"fingerprint"`
	Actor       string    `json:"actor"`
	Note        string    `json:"note,omitempty"`
	ConfirmedAt time.Time `json:"confirmed_at"`
}

type ScopeImpact struct {
	Scope  string   `json:"scope"`
	Risk   string   `json:"risk"`
	Fields []string `json:"fields,omitempty"`
	Reason string   `json:"reason"`
}

type PermissionImpact struct {
	Scopes        []ScopeImpact `json:"scopes"`
	DataClasses   []string      `json:"data_classes"`
	CrossTenant   bool          `json:"cross_tenant"`
	MaximumRisk   string        `json:"maximum_risk"`
	SensitiveData bool          `json:"sensitive_data"`
}

type CostEstimate struct {
	Currency          string  `json:"currency"`
	Base              float64 `json:"base"`
	PerRecord         float64 `json:"per_record"`
	PermissionPremium float64 `json:"permission_premium"`
	Total             float64 `json:"total"`
	Formula           string  `json:"formula"`
}

type Estimate struct {
	Method                string           `json:"method"`
	DatasetVersion        string           `json:"dataset_version"`
	TotalRecords          int              `json:"total_records"`
	EstimatedRecall       int              `json:"estimated_recall"`
	RecallRatio           float64          `json:"recall_ratio"`
	Cost                  CostEstimate     `json:"cost"`
	Permissions           PermissionImpact `json:"permissions"`
	BroadConditions       []BroadCondition `json:"broad_conditions"`
	RequiresConfirmation  bool             `json:"requires_confirmation"`
	UnconfirmedConditions []string         `json:"unconfirmed_conditions"`
	EstimatedAt           time.Time        `json:"estimated_at"`
	Failures              []RecordFailure  `json:"failures,omitempty"`
}

type PlanMeta struct {
	ID              string    `json:"id"`
	Name            string    `json:"name"`
	Domain          string    `json:"domain"`
	Description     string    `json:"description,omitempty"`
	CreatedBy       string    `json:"created_by"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
	LatestVersion   int       `json:"latest_version"`
	SelectedVersion int       `json:"selected_version,omitempty"`
}

type Selection struct {
	Actor              string             `json:"actor"`
	Rationale          string             `json:"rationale"`
	ChosenVersion      int                `json:"chosen_version"`
	ComparedVersions   []int              `json:"compared_versions,omitempty"`
	EstimateSnapshot   Estimate           `json:"estimate_snapshot"`
	ExperimentSnapshot ExperimentSnapshot `json:"experiment_snapshot"`
	SelectedAt         time.Time          `json:"selected_at"`
}

type ExperimentSnapshot struct {
	CapturedAt     time.Time          `json:"captured_at"`
	DatasetVersion string             `json:"dataset_version"`
	Source         string             `json:"source"`
	FilterHash     string             `json:"filter_hash"`
	Metrics        map[string]float64 `json:"metrics"`
	Notes          string             `json:"notes,omitempty"`
}

type RollbackPoint struct {
	TargetVersion int       `json:"target_version"`
	TargetFile    string    `json:"target_file"`
	FilterHash    string    `json:"filter_hash"`
	RecordedAt    time.Time `json:"recorded_at"`
	Reason        string    `json:"reason,omitempty"`
	Actor         string    `json:"actor,omitempty"`
}

type Version struct {
	PlanID          string               `json:"plan_id"`
	Version         int                  `json:"version"`
	ParentVersion   int                  `json:"parent_version,omitempty"`
	Strategy        string               `json:"strategy"`
	Title           string               `json:"title"`
	Description     string               `json:"description,omitempty"`
	CreatedBy       string               `json:"created_by"`
	CreatedAt       time.Time            `json:"created_at"`
	Filters         []Condition          `json:"filters"`
	FilterHash      string               `json:"filter_hash"`
	Estimate        Estimate             `json:"estimate"`
	BroadConditions []BroadCondition     `json:"broad_conditions"`
	Confirmations   []Confirmation       `json:"confirmations"`
	Selections      []Selection          `json:"selections,omitempty"`
	Experiments     []ExperimentSnapshot `json:"experiments,omitempty"`
	RollbackPoint   *RollbackPoint       `json:"rollback_point,omitempty"`
}

type FilterChange struct {
	Kind       string     `json:"kind"`
	FilterID   string     `json:"filter_id"`
	Field      string     `json:"field"`
	Before     *Condition `json:"before,omitempty"`
	After      *Condition `json:"after,omitempty"`
	Broadening bool       `json:"broadening"`
	Reasons    []string   `json:"reasons,omitempty"`
}

type EstimateDelta struct {
	RecallDelta     int      `json:"recall_delta"`
	RecallPercent   float64  `json:"recall_percent"`
	CostDelta       float64  `json:"cost_delta"`
	CostPercent     float64  `json:"cost_percent"`
	AddedScopes     []string `json:"added_scopes"`
	RemovedScopes   []string `json:"removed_scopes"`
	RiskFrom        string   `json:"risk_from"`
	RiskTo          string   `json:"risk_to"`
	CrossTenantFrom bool     `json:"cross_tenant_from"`
	CrossTenantTo   bool     `json:"cross_tenant_to"`
}

type VersionView struct {
	PlanID               string               `json:"plan_id"`
	Version              int                  `json:"version"`
	ParentVersion        int                  `json:"parent_version,omitempty"`
	Strategy             string               `json:"strategy"`
	Title                string               `json:"title"`
	Description          string               `json:"description,omitempty"`
	CreatedBy            string               `json:"created_by"`
	CreatedAt            time.Time            `json:"created_at"`
	Filters              []Condition          `json:"filters"`
	FilterHash           string               `json:"filter_hash"`
	Estimate             Estimate             `json:"estimate"`
	BroadConditions      []BroadCondition     `json:"broad_conditions"`
	Confirmations        []Confirmation       `json:"confirmations"`
	Selections           []Selection          `json:"selections,omitempty"`
	Experiments          []ExperimentSnapshot `json:"experiments,omitempty"`
	RollbackPoint        *RollbackPoint       `json:"rollback_point,omitempty"`
	Executable           bool                 `json:"executable"`
	MissingConfirmations []string             `json:"missing_confirmations,omitempty"`
}

type CompareResult struct {
	PlanID             string           `json:"plan_id"`
	Left               VersionView      `json:"left"`
	Right              VersionView      `json:"right"`
	FilterChanges      []FilterChange   `json:"filter_changes"`
	EstimateDelta      EstimateDelta    `json:"estimate_delta"`
	Broadening         bool             `json:"broadening"`
	NewBroadConditions []BroadCondition `json:"new_broad_conditions"`
}

type RecordFailure struct {
	RecordID string `json:"record_id"`
	FilterID string `json:"filter_id,omitempty"`
	Field    string `json:"field,omitempty"`
	Reason   string `json:"reason"`
}

type RecallResult struct {
	PlanID         string          `json:"plan_id"`
	Version        int             `json:"version"`
	DatasetVersion string          `json:"dataset_version"`
	TotalRecords   int             `json:"total_records"`
	TotalMatched   int             `json:"total_matched"`
	Returned       int             `json:"returned"`
	Truncated      bool            `json:"truncated"`
	Records        []Record        `json:"records"`
	RecordIDs      []string        `json:"record_ids,omitempty"`
	Failures       []RecordFailure `json:"failures"`
	StartedAt      time.Time       `json:"started_at"`
	DurationMS     int64           `json:"duration_ms"`
}

type Record struct {
	ID             string    `json:"id"`
	Tenant         string    `json:"tenant"`
	Department     string    `json:"department"`
	Region         string    `json:"region"`
	Classification string    `json:"classification"`
	Status         string    `json:"status"`
	Owner          string    `json:"owner"`
	CreatedAt      time.Time `json:"created_at"`
	Amount         any       `json:"amount"`
	Tags           []string  `json:"tags"`
	Channel        string    `json:"channel"`
	Summary        string    `json:"summary"`
	Defects        []string  `json:"-"`
}

type CacheEnvelope struct {
	PlanID         string       `json:"plan_id"`
	PlanVersion    int          `json:"plan_version"`
	FilterHash     string       `json:"filter_hash"`
	DatasetVersion string       `json:"dataset_version"`
	RequestKey     string       `json:"request_key"`
	Limit          int          `json:"limit"`
	CreatedAt      time.Time    `json:"created_at"`
	Recall         RecallResult `json:"recall"`
}

type DiffScope struct {
	AgainstVersion int      `json:"against_version"`
	AddedCount     int      `json:"added_count"`
	RemovedCount   int      `json:"removed_count"`
	AddedSample    []string `json:"added_sample"`
	RemovedSample  []string `json:"removed_sample"`
	SampleLimit    int      `json:"sample_limit"`
	Truncated      bool     `json:"truncated"`
}

type Execution struct {
	PlanID         string       `json:"plan_id"`
	Version        int          `json:"version"`
	FilterHash     string       `json:"filter_hash"`
	CacheKey       string       `json:"cache_key"`
	CacheHit       bool         `json:"cache_hit"`
	DatasetVersion string       `json:"dataset_version"`
	Predicted      Estimate     `json:"predicted"`
	Recall         RecallResult `json:"recall"`
	DiffScope      *DiffScope   `json:"diff_scope,omitempty"`
	FailureLogPath string       `json:"failure_log_path"`
	Verification   Verification `json:"verification"`
	ExecutedAt     time.Time    `json:"executed_at"`
}

type Verification struct {
	Status string   `json:"status"`
	Notes  []string `json:"notes,omitempty"`
}

type FailureLog struct {
	PlanID     string          `json:"plan_id,omitempty"`
	Version    int             `json:"version,omitempty"`
	Source     string          `json:"source"`
	CapturedAt time.Time       `json:"captured_at"`
	Failures   []RecordFailure `json:"failures"`
}
