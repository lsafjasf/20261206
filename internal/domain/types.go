package domain

import "time"

type ToolMode string

const (
	ModeNormal      ToolMode = "normal"
	ModeDegraded    ToolMode = "degraded"
	ModeUnavailable ToolMode = "unavailable"
)

type SideEffect struct {
	Scope        string   `json:"scope"`
	Targets      []string `json:"targets"`
	Irreversible bool     `json:"irreversible"`
}

type Tool struct {
	ID            string     `json:"id"`
	Version       string     `json:"version"`
	Description   string     `json:"description,omitempty"`
	Capabilities  []string   `json:"capabilities"`
	Permissions   []string   `json:"permissions"`
	EstimatedCost float64    `json:"estimated_cost"`
	Mode          ToolMode   `json:"mode"`
	SideEffect    SideEffect `json:"side_effect"`
}

type User struct {
	ID          string   `json:"id"`
	Permissions []string `json:"permissions"`
}

type PlanRequest struct {
	Goal          string         `json:"goal"`
	Capability    string         `json:"capability"`
	Actor         string         `json:"actor,omitempty"`
	Budget        *float64       `json:"budget,omitempty"`
	PreferredTool string         `json:"preferred_tool,omitempty"`
	Parameters    map[string]any `json:"parameters,omitempty"`
}

type Candidate struct {
	ToolID             string   `json:"tool_id"`
	ToolVersion        string   `json:"tool_version"`
	Capabilities       []string `json:"capabilities"`
	Permissions        []string `json:"permissions"`
	GrantedPermissions []string `json:"granted_permissions"`
	MissingPermissions []string `json:"missing_permissions"`
	EstimatedCost      float64  `json:"estimated_cost"`
	WithinBudget       bool     `json:"within_budget"`
	SideEffectScope    string   `json:"side_effect_scope"`
	Targets            []string `json:"targets"`
	Irreversible       bool     `json:"irreversible"`
	Mode               ToolMode `json:"mode"`
	Eligible           bool     `json:"eligible"`
	Selected           bool     `json:"selected"`
	IneligibleReasons  []string `json:"ineligible_reasons,omitempty"`
}

type Difference struct {
	Field   string `json:"field"`
	ToolA   string `json:"tool_a"`
	ToolB   string `json:"tool_b"`
	A       any    `json:"a"`
	B       any    `json:"b"`
	Delta   any    `json:"delta,omitempty"`
	OnlyInA any    `json:"only_in_a,omitempty"`
	OnlyInB any    `json:"only_in_b,omitempty"`
	Changed bool   `json:"changed"`
}

type Comparison struct {
	ToolA                   string       `json:"tool_a"`
	ToolVersionA            string       `json:"tool_version_a"`
	ToolB                   string       `json:"tool_b"`
	ToolVersionB            string       `json:"tool_version_b"`
	OverlappingCapabilities []string     `json:"overlapping_capabilities"`
	Differences             []Difference `json:"differences"`
}

type Decision struct {
	SelectedToolID      string   `json:"selected_tool_id,omitempty"`
	SelectedToolVersion string   `json:"selected_tool_version,omitempty"`
	Rationale           string   `json:"rationale"`
	Policy              string   `json:"policy"`
	RequiresApproval    bool     `json:"requires_approval"`
	ApprovalReasons     []string `json:"approval_reasons"`
}

type PermissionCheck struct {
	Permission string    `json:"permission"`
	Granted    bool      `json:"granted"`
	CheckedAt  time.Time `json:"checked_at"`
}

type ApprovalRecord struct {
	ID                      string    `json:"id"`
	Approver                string    `json:"approver"`
	Decision                string    `json:"decision"`
	ToolID                  string    `json:"tool_id"`
	ToolVersion             string    `json:"tool_version"`
	Note                    string    `json:"note,omitempty"`
	AcknowledgeIrreversible bool      `json:"acknowledge_irreversible"`
	PermissionSnapshot      []string  `json:"permission_snapshot"`
	CreatedAt               time.Time `json:"created_at"`
}

type MockResponse struct {
	Status                string            `json:"status"`
	ToolID                string            `json:"tool_id"`
	ToolVersion           string            `json:"tool_version"`
	EffectiveCapabilities []string          `json:"effective_capabilities,omitempty"`
	PermissionChecks      []PermissionCheck `json:"permission_checks"`
	Output                any               `json:"output,omitempty"`
	Message               string            `json:"message,omitempty"`
}

type ExecutionRecord struct {
	ID               string            `json:"id"`
	ApprovalID       string            `json:"approval_id"`
	ToolID           string            `json:"tool_id"`
	ToolVersion      string            `json:"tool_version"`
	Status           string            `json:"status"`
	StartedAt        time.Time         `json:"started_at"`
	FinishedAt       time.Time         `json:"finished_at"`
	PermissionChecks []PermissionCheck `json:"permission_checks"`
	Result           any               `json:"result,omitempty"`
	FailureCode      string            `json:"failure_code,omitempty"`
	MockResponse     *MockResponse     `json:"mock_response,omitempty"`
}

type HistoryEvent struct {
	At      time.Time `json:"at"`
	Type    string    `json:"type"`
	Message string    `json:"message"`
}

type Plan struct {
	ID                 string            `json:"plan_id"`
	State              string            `json:"state"`
	CreatedAt          time.Time         `json:"created_at"`
	UpdatedAt          time.Time         `json:"updated_at"`
	Request            PlanRequest       `json:"request"`
	Actor              string            `json:"actor"`
	PermissionSnapshot []string          `json:"permission_snapshot"`
	Candidates         []Candidate       `json:"candidates"`
	Comparisons        []Comparison      `json:"comparisons"`
	Decision           Decision          `json:"decision"`
	Approval           *ApprovalRecord   `json:"approval,omitempty"`
	ApprovalHistory    []*ApprovalRecord `json:"approval_history,omitempty"`
	Execution          *ExecutionRecord  `json:"execution,omitempty"`
	History            []HistoryEvent    `json:"history"`
	ReplaySHA256       string            `json:"replay_sha256"`
	PlanFile           string            `json:"plan_file,omitempty"`
	AuditFile          string            `json:"audit_file,omitempty"`
	FailuresFile       string            `json:"failures_file,omitempty"`
}
