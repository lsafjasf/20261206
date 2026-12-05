package domain

import "time"

const (
	PlanPendingConfirmation = "pending_confirmation"
	PlanApproved            = "approved"
	PlanCompleted           = "completed"
	PlanRejected            = "rejected"
)

const (
	MockOK                 = "ok"
	MockCapabilityDegraded = "capability_degraded"
	MockPermissionDenied   = "permission_denied"
	MockUnavailable        = "unavailable"
	MockVersionMismatch    = "version_mismatch"
)

type FailureRecord struct {
	ID                 string            `json:"id"`
	PlanID             string            `json:"plan_id"`
	CreatedAt          time.Time         `json:"created_at"`
	Stage              string            `json:"stage"`
	Code               string            `json:"code"`
	Message            string            `json:"message"`
	ToolID             string            `json:"tool_id"`
	ToolVersion        string            `json:"tool_version"`
	ExpectedVersion    string            `json:"expected_version"`
	ApprovalID         string            `json:"approval_id,omitempty"`
	PermissionSnapshot []string          `json:"permission_snapshot"`
	PermissionChecks   []PermissionCheck `json:"permission_checks"`
	MockResponse       *MockResponse     `json:"mock_response,omitempty"`
	AutomaticFallback  bool              `json:"automatic_fallback"`
	StateAfter         string            `json:"state_after"`
}

type AuditRecord struct {
	ID          string          `json:"id"`
	At          time.Time       `json:"at"`
	Type        string          `json:"type"`
	Actor       string          `json:"actor"`
	PlanID      string          `json:"plan_id"`
	ToolID      string          `json:"tool_id,omitempty"`
	ToolVersion string          `json:"tool_version,omitempty"`
	Rationale   string          `json:"rationale,omitempty"`
	Approval    *ApprovalRecord `json:"approval,omitempty"`
	Details     map[string]any  `json:"details,omitempty"`
}
