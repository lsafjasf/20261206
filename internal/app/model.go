package app

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
	"time"
)

const SchemaVersion = 1

type Role string

const (
	RoleAdmin  Role = "admin"
	RoleEditor Role = "editor"
	RoleViewer Role = "viewer"
)

const (
	PermissionRunsRead    = "runs:read"
	PermissionRunsWrite   = "runs:write"
	PermissionRunsRetry   = "runs:retry"
	PermissionArchiveRead = "archive:read"
)

type Actor struct {
	Name string `json:"name"`
	Role Role   `json:"role"`
}

func NormalizeActor(name, role string) Actor {
	if strings.TrimSpace(name) == "" {
		name = "operator"
	}
	normalized := Role(strings.ToLower(strings.TrimSpace(role)))
	switch normalized {
	case "":
		return Actor{Name: name, Role: RoleEditor}
	case RoleAdmin:
		return Actor{Name: name, Role: RoleAdmin}
	case RoleEditor:
		return Actor{Name: name, Role: RoleEditor}
	case RoleViewer:
		return Actor{Name: name, Role: RoleViewer}
	default:
		return Actor{Name: name, Role: RoleViewer}
	}
}

func PermissionsFor(role Role) []string {
	switch role {
	case RoleAdmin:
		return []string{PermissionRunsRead, PermissionRunsWrite, PermissionRunsRetry, PermissionArchiveRead}
	case RoleEditor:
		return []string{PermissionRunsRead, PermissionRunsWrite, PermissionRunsRetry, PermissionArchiveRead}
	default:
		return []string{PermissionRunsRead}
	}
}

func (actor Actor) Can(permission string) bool {
	for _, allowed := range PermissionsFor(actor.Role) {
		if allowed == permission {
			return true
		}
	}
	return false
}

func VisibilityFor(actor Actor) []Role {
	if actor.Role == RoleAdmin {
		return []Role{RoleAdmin}
	}
	return []Role{RoleAdmin, RoleEditor}
}

func CanViewArchive(actor Actor, record ArchiveRecord) bool {
	if !actor.Can(PermissionArchiveRead) {
		return false
	}
	for _, role := range record.VisibleTo {
		if role == actor.Role {
			return true
		}
	}
	return false
}

const (
	RunCompleted = "completed"
	RunPartial   = "partial"
	RunFailed    = "failed"

	BranchCompleted = "completed"
	BranchFailed    = "failed"

	AttemptSucceeded = "succeeded"
	AttemptFailed    = "failed"

	ProcessingValidated = "validated"
	ProcessingBlocked   = "blocked"
)

type FailureDefinition struct {
	ID      string `json:"id"`
	Variant string `json:"variant,omitempty"`
	Match   string `json:"match,omitempty"`
	Reason  string `json:"reason,omitempty"`
}

func (failure FailureDefinition) Applies(answer, variant string) bool {
	if strings.TrimSpace(failure.Variant) != "" &&
		strings.EqualFold(strings.TrimSpace(failure.Variant), strings.TrimSpace(variant)) {
		return true
	}
	needle := strings.TrimSpace(failure.Match)
	if needle == "" {
		return false
	}
	return strings.Contains(strings.ToLower(answer), strings.ToLower(needle)) ||
		strings.Contains(strings.ToLower(variant), strings.ToLower(needle))
}

type Baseline struct {
	ID                 string              `json:"id"`
	Answer             string              `json:"answer"`
	Variants           []string            `json:"variants"`
	ModelVersion       string              `json:"modelVersion"`
	Protected          []ProtectedFragment `json:"protected"`
	FailureDefinitions []FailureDefinition `json:"failureDefinitions"`
	CreatedAt          time.Time           `json:"createdAt"`
}

type Attempt struct {
	ID              string     `json:"id"`
	Number          int        `json:"number"`
	Status          string     `json:"status"`
	ProcessingState string     `json:"processingState"`
	Output          string     `json:"output,omitempty"`
	Validation      Validation `json:"validation"`
	Error           string     `json:"error,omitempty"`
	IgnoredFailures []string   `json:"ignoredFailures,omitempty"`
	StartedAt       time.Time  `json:"startedAt"`
	FinishedAt      time.Time  `json:"finishedAt"`
	SnapshotID      string     `json:"snapshotId"`
}

type Branch struct {
	ID               string    `json:"id"`
	Variant          string    `json:"variant"`
	Label            string    `json:"label"`
	Status           string    `json:"status"`
	CurrentAttemptID string    `json:"currentAttemptId"`
	Attempts         []Attempt `json:"attempts"`
}

func (branch Branch) CurrentAttempt() *Attempt {
	for index := len(branch.Attempts) - 1; index >= 0; index-- {
		if branch.Attempts[index].ID == branch.CurrentAttemptID {
			return &branch.Attempts[index]
		}
	}
	if len(branch.Attempts) == 0 {
		return nil
	}
	return &branch.Attempts[len(branch.Attempts)-1]
}

type Snapshot struct {
	ID         string     `json:"id"`
	RunID      string     `json:"runId"`
	BaselineID string     `json:"baselineId"`
	BranchID   string     `json:"branchId"`
	AttemptID  string     `json:"attemptId"`
	At         time.Time  `json:"at"`
	Status     string     `json:"status"`
	Output     string     `json:"output,omitempty"`
	Validation Validation `json:"validation"`
	Error      string     `json:"error,omitempty"`
}

type Run struct {
	ID        string     `json:"id"`
	Title     string     `json:"title"`
	Status    string     `json:"status"`
	CreatedAt time.Time  `json:"createdAt"`
	UpdatedAt time.Time  `json:"updatedAt"`
	Baseline  Baseline   `json:"baseline"`
	Branches  []Branch   `json:"branches"`
	Snapshots []Snapshot `json:"snapshots"`
}

type ArchiveRecord struct {
	ID                 string              `json:"id"`
	Action             string              `json:"action"`
	CreatedAt          time.Time           `json:"createdAt"`
	Actor              Actor               `json:"actor"`
	Permissions        []string            `json:"permissions"`
	VisibleTo          []Role              `json:"visibleTo"`
	RunID              string              `json:"runId"`
	BaselineID         string              `json:"baselineId"`
	BranchIDs          []string            `json:"branchIds,omitempty"`
	InputVariants      []string            `json:"inputVariants"`
	ModelVersion       string              `json:"modelVersion"`
	FailureDefinitions []FailureDefinition `json:"failureDefinitions"`
	IgnoredFailures    []string            `json:"ignoredFailures,omitempty"`
}

type State struct {
	SchemaVersion int             `json:"schemaVersion"`
	UpdatedAt     time.Time       `json:"updatedAt"`
	Runs          []Run           `json:"runs"`
	Archive       []ArchiveRecord `json:"archive"`
}

type CreateRunRequest struct {
	Title              string              `json:"title,omitempty"`
	Answer             string              `json:"answer"`
	Variants           []string            `json:"variants"`
	ModelVersion       string              `json:"modelVersion"`
	FailureDefinitions []FailureDefinition `json:"failureDefinitions,omitempty"`
	Protected          []string            `json:"protected,omitempty"`
}

type RetryRequest struct {
	BranchIDs      []string `json:"branchIds,omitempty"`
	IgnoreFailures []string `json:"ignoreFailures,omitempty"`
}

func newID(prefix string) string {
	buffer := make([]byte, 8)
	if _, err := rand.Read(buffer); err != nil {
		return fmt.Sprintf("%s_%d", prefix, time.Now().UnixNano())
	}
	return prefix + "_" + hex.EncodeToString(buffer)
}

func stableBranchID(variant string, index int) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%d\x00%s", index, variant)))
	return "br_" + hex.EncodeToString(sum[:6])
}

func computeRunStatus(branches []Branch) string {
	if len(branches) == 0 {
		return RunFailed
	}
	completed, failed := 0, 0
	for _, branch := range branches {
		switch branch.Status {
		case BranchCompleted:
			completed++
		case BranchFailed:
			failed++
		}
	}
	switch {
	case completed == len(branches):
		return RunCompleted
	case failed == len(branches):
		return RunFailed
	default:
		return RunPartial
	}
}

func normalizeVariants(variants []string) []string {
	seen := make(map[string]bool)
	result := make([]string, 0, len(variants))
	for _, variant := range variants {
		variant = strings.TrimSpace(variant)
		if variant == "" || seen[variant] {
			continue
		}
		seen[variant] = true
		result = append(result, variant)
	}
	if len(result) == 0 {
		result = []string{"formal", "concise", "natural"}
	}
	return result
}

func normalizeFailures(definitions []FailureDefinition) []FailureDefinition {
	result := append([]FailureDefinition(nil), definitions...)
	seen := make(map[string]bool)
	for index := range result {
		result[index].ID = strings.TrimSpace(result[index].ID)
		if result[index].ID == "" {
			result[index].ID = newID("fail")
		}
		result[index].Variant = strings.TrimSpace(result[index].Variant)
		result[index].Match = strings.TrimSpace(result[index].Match)
		result[index].Reason = strings.TrimSpace(result[index].Reason)
		if result[index].Reason == "" {
			result[index].Reason = "mock generation branch failed"
		}
		if seen[result[index].ID] {
			result[index].ID = newID("fail")
		}
		seen[result[index].ID] = true
	}
	return result
}

func ensureSortedUnique(values []string) []string {
	seen := make(map[string]bool)
	result := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		result = append(result, value)
	}
	sort.Strings(result)
	return result
}
