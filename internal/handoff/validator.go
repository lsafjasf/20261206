package handoff

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

type fieldKind string

const (
	fieldString fieldKind = "string"
	fieldNumber fieldKind = "number"
)

type fieldSpec struct {
	Kind     fieldKind
	Required bool
}

var currentFields = map[string]fieldSpec{
	"output":     {Kind: fieldString, Required: true},
	"trace_id":   {Kind: fieldString, Required: true},
	"confidence": {Kind: fieldNumber},
}

var compatibleAliases = map[string]map[string]string{
	ToolVersionCurrent: {},
	ToolVersionCompatible: {
		"result": "output",
		"score":  "confidence",
		"trace":  "trace_id",
	},
}

func Validate(sub Submission, current Checkpoint, now time.Time) Assessment {
	var compatible, rejected []Reason

	validateTool(sub.Tool, &compatible, &rejected)
	mapped := validateParameters(sub.Tool, sub.Parameters, &compatible, &rejected)
	validatePayloads(sub, &compatible, &rejected)
	validateLease(sub, current, now, &compatible, &rejected)
	validateCheckpoint(sub, current, &compatible, &rejected)

	if len(rejected) == 0 {
		return Assessment{
			Compatible:       true,
			Compatibility:    compatible,
			MappedParameters: mapped,
		}
	}

	fallback := strings.TrimSpace(sub.OriginAgentID)
	if fallback == "" {
		fallback = "original-agent"
	}
	return Assessment{
		Compatible:       false,
		Compatibility:    compatible,
		RejectionReasons: rejected,
		FallbackAgentID:  fallback,
		FallbackReason:   rejected[0].Code,
		MappedParameters: mapped,
	}
}

func validateTool(tool ToolDescriptor, compatible, rejected *[]Reason) {
	if tool.Name != ToolName {
		appendReason(rejected, "TOOL_NAME_UNSUPPORTED", "tool.name",
			fmt.Sprintf("tool %q is not recognized; expected %q", tool.Name, ToolName))
		return
	}
	appendReason(compatible, "TOOL_NAME_SUPPORTED", "tool.name", "tool name is supported")

	switch tool.Version {
	case ToolVersionCurrent:
		appendReason(compatible, "TOOL_VERSION_ACTIVE", "tool.version",
			fmt.Sprintf("tool version %s is active", tool.Version))
	case ToolVersionCompatible:
		appendReason(compatible, "TOOL_VERSION_COMPATIBLE", "tool.version",
			fmt.Sprintf("tool version %s is accepted with explicit field aliases", tool.Version))
	case ToolVersionDeprecated:
		appendReason(rejected, "TOOL_VERSION_DEPRECATED", "tool.version",
			fmt.Sprintf("tool version %s is retired and cannot be delivered", tool.Version))
	default:
		appendReason(rejected, "TOOL_VERSION_UNKNOWN", "tool.version",
			fmt.Sprintf("tool version %q is not registered", tool.Version))
	}
}

func validateParameters(tool ToolDescriptor, parameters map[string]json.RawMessage, compatible, rejected *[]Reason) map[string]json.RawMessage {
	rejectedBefore := len(*rejected)
	mapped := make(map[string]json.RawMessage, len(parameters))
	aliases := compatibleAliases[tool.Version]
	sourceField := make(map[string]string, len(parameters))

	for name, raw := range parameters {
		target := name
		if alias, ok := aliases[name]; ok {
			target = alias
		}
		if _, ok := currentFields[target]; !ok {
			appendReason(rejected, "FIELD_UNMAPPABLE", "parameters."+name,
				fmt.Sprintf("parameter %q has no mapping in the current schema", name))
			continue
		}
		if previous, exists := sourceField[target]; exists {
			appendReason(rejected, "FIELD_MAPPING_CONFLICT", "parameters."+name,
				fmt.Sprintf("parameters %q and %q both map to %q", previous, name, target))
			continue
		}
		sourceField[target] = name
		mapped[target] = raw
	}

	for name, spec := range currentFields {
		raw, ok := mapped[name]
		if !ok {
			if spec.Required {
				appendReason(rejected, "FIELD_MISSING", "parameters."+name,
					fmt.Sprintf("required parameter %q is missing", name))
			}
			continue
		}
		if !matchesKind(raw, spec.Kind) {
			appendReason(rejected, "FIELD_TYPE_MISMATCH", "parameters."+name,
				fmt.Sprintf("parameter %q must be a JSON %s", name, spec.Kind))
		}
	}

	if len(parameters) > 0 && len(*rejected) == rejectedBefore {
		appendReason(compatible, "PARAMETERS_COMPATIBLE", "parameters",
			"all parameter fields map to the current schema")
	}
	return mapped
}

func matchesKind(raw json.RawMessage, kind fieldKind) bool {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return false
	}
	switch kind {
	case fieldString:
		var value string
		return json.Unmarshal(trimmed, &value) == nil
	case fieldNumber:
		var value json.Number
		return json.Unmarshal(trimmed, &value) == nil
	default:
		return false
	}
}

func validatePayloads(sub Submission, compatible, rejected *[]Reason) {
	if len(bytes.TrimSpace(sub.Candidate)) == 0 || !json.Valid(sub.Candidate) {
		appendReason(rejected, "CANDIDATE_INVALID", "candidate", "candidate must be valid JSON")
	} else {
		appendReason(compatible, "CANDIDATE_PRESERVED", "candidate", "candidate payload is retained verbatim")
	}
	if len(bytes.TrimSpace(sub.Plan)) > 0 && !json.Valid(sub.Plan) {
		appendReason(rejected, "PLAN_INVALID", "plan", "plan must be valid JSON when present")
	} else {
		appendReason(compatible, "PLAN_PRESERVED", "plan", "old plan payload is retained verbatim")
	}
}

func validateLease(sub Submission, current Checkpoint, now time.Time, compatible, rejected *[]Reason) {
	rejectedBefore := len(*rejected)
	lease := sub.Lease
	if strings.TrimSpace(lease.ID) == "" {
		appendReason(rejected, "LEASE_ID_MISSING", "lease.id", "lease id is required")
	}
	if lease.Status != "active" {
		appendReason(rejected, "LEASE_INACTIVE", "lease.status",
			fmt.Sprintf("lease status %q is not active", lease.Status))
	}
	if lease.TaskID != sub.TaskID {
		appendReason(rejected, "LEASE_TASK_MISMATCH", "lease.task_id", "lease belongs to a different task")
	}
	if lease.SubagentID != sub.SubagentID {
		appendReason(rejected, "LEASE_SUBAGENT_MISMATCH", "lease.subagent_id", "lease belongs to a different subagent")
	}
	if lease.Checkpoint != sub.Checkpoint {
		appendReason(rejected, "LEASE_CHECKPOINT_MISMATCH", "lease.checkpoint",
			"submission checkpoint does not match lease checkpoint")
	}
	if current.TaskID != "" && lease.Checkpoint != current.Version {
		appendReason(rejected, "LEASE_STALE_CHECKPOINT", "lease.checkpoint",
			fmt.Sprintf("lease references checkpoint %d but the current checkpoint is %d", lease.Checkpoint, current.Version))
	}
	if lease.ExpiresAt.IsZero() || !lease.ExpiresAt.After(now) {
		appendReason(rejected, "LEASE_EXPIRED", "lease.expires_at", "lease is missing an expiry or has expired")
	}
	if len(*rejected) == rejectedBefore {
		appendReason(compatible, "LEASE_VALID", "lease",
			fmt.Sprintf("lease %s is active until %s", lease.ID, lease.ExpiresAt.UTC().Format(time.RFC3339)))
	}
}

func validateCheckpoint(sub Submission, current Checkpoint, compatible, rejected *[]Reason) {
	if current.TaskID == "" {
		appendReason(rejected, "CHECKPOINT_MISSING", "checkpoint",
			fmt.Sprintf("task %q has no checkpoint to receive this result", sub.TaskID))
		return
	}
	if current.TaskID != sub.TaskID {
		appendReason(rejected, "CHECKPOINT_TASK_MISMATCH", "checkpoint", "current checkpoint belongs to a different task")
		return
	}
	if sub.Checkpoint != current.Version {
		appendReason(rejected, "STALE_CHECKPOINT", "checkpoint",
			fmt.Sprintf("result is based on checkpoint %d, but checkpoint %d is current", sub.Checkpoint, current.Version))
		return
	}
	appendReason(compatible, "CHECKPOINT_CURRENT", "checkpoint",
		fmt.Sprintf("result is based on current checkpoint %d", current.Version))
}
