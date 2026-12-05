package handoff

import (
	"encoding/json"
	"time"
)

const (
	ToolName = "subagent.result"

	ToolVersionCurrent    = "2.0"
	ToolVersionCompatible = "1.0"
	ToolVersionDeprecated = "0.9"

	StatusAccepted = "accepted"
	StatusFallback = "fallback"
)

type Reason struct {
	Code    string `json:"code"`
	Field   string `json:"field,omitempty"`
	Message string `json:"message"`
}

type ToolDescriptor struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

type Lease struct {
	ID         string    `json:"id"`
	TaskID     string    `json:"task_id"`
	SubagentID string    `json:"subagent_id"`
	Checkpoint uint64    `json:"checkpoint"`
	Status     string    `json:"status"`
	ExpiresAt  time.Time `json:"expires_at"`
}

type Submission struct {
	TaskID        string                     `json:"task_id"`
	SubagentID    string                     `json:"subagent_id"`
	OriginAgentID string                     `json:"origin_agent_id"`
	Tool          ToolDescriptor             `json:"tool"`
	Lease         Lease                      `json:"lease"`
	Checkpoint    uint64                     `json:"checkpoint"`
	Parameters    map[string]json.RawMessage `json:"parameters"`
	Candidate     json.RawMessage            `json:"candidate"`
	Plan          json.RawMessage            `json:"plan"`
}

type Handoff struct {
	ID               string                     `json:"id"`
	TaskID           string                     `json:"task_id"`
	SubagentID       string                     `json:"subagent_id"`
	Status           string                     `json:"status"`
	Compatible       bool                       `json:"compatible"`
	Compatibility    []Reason                   `json:"compatibility"`
	RejectionReasons []Reason                   `json:"rejection_reasons"`
	FallbackAgentID  string                     `json:"fallback_agent_id,omitempty"`
	FallbackReason   string                     `json:"fallback_reason,omitempty"`
	Tool             ToolDescriptor             `json:"tool"`
	LeaseID          string                     `json:"lease_id"`
	CheckpointBefore uint64                     `json:"checkpoint_before"`
	CheckpointAfter  uint64                     `json:"checkpoint_after"`
	Parameters       map[string]json.RawMessage `json:"parameters"`
	MappedParameters map[string]json.RawMessage `json:"mapped_parameters,omitempty"`
	Candidate        json.RawMessage            `json:"candidate"`
	Plan             json.RawMessage            `json:"plan"`
	CreatedAt        time.Time                  `json:"created_at"`
}

type Assessment struct {
	Compatible       bool                       `json:"compatible"`
	Compatibility    []Reason                   `json:"compatibility"`
	RejectionReasons []Reason                   `json:"rejection_reasons"`
	FallbackAgentID  string                     `json:"fallback_agent_id,omitempty"`
	FallbackReason   string                     `json:"fallback_reason,omitempty"`
	MappedParameters map[string]json.RawMessage `json:"mapped_parameters,omitempty"`
}

type Checkpoint struct {
	TaskID     string          `json:"task_id"`
	Version    uint64          `json:"version"`
	LeaseID    string          `json:"lease_id,omitempty"`
	SubagentID string          `json:"subagent_id,omitempty"`
	Candidate  json.RawMessage `json:"candidate"`
	Plan       json.RawMessage `json:"plan"`
	UpdatedAt  time.Time       `json:"updated_at"`
}

type SubmitResult struct {
	Handoff    Handoff    `json:"handoff"`
	Checkpoint Checkpoint `json:"checkpoint"`
}

func appendReason(dst *[]Reason, code, field, message string) {
	*dst = append(*dst, Reason{Code: code, Field: field, Message: message})
}
