package handoff

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var testNow = time.Date(2026, 12, 6, 8, 0, 0, 0, time.UTC)

func newTestService(t *testing.T) (*Service, *Store) {
	t.Helper()
	store, err := NewStore(filepath.Join(t.TempDir(), "handoffs.json"))
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	service := NewService(store)
	service.SetClock(func() time.Time { return testNow })
	return service, store
}

func seedTask(t *testing.T, service *Service, taskID string, version uint64) Checkpoint {
	t.Helper()
	cp, err := service.CreateCheckpoint(
		taskID,
		version,
		json.RawMessage(`{"summary":"committed result"}`),
		json.RawMessage(`{"summary":"old committed plan"}`),
	)
	if err != nil {
		t.Fatalf("CreateCheckpoint: %v", err)
	}
	return cp
}

func submission(taskID string, version uint64, toolVersion string) Submission {
	return Submission{
		TaskID:        taskID,
		SubagentID:    "nested-worker",
		OriginAgentID: "root-agent",
		Tool: ToolDescriptor{
			Name:    ToolName,
			Version: toolVersion,
		},
		Lease: Lease{
			ID:         "lease-" + taskID,
			TaskID:     taskID,
			SubagentID: "nested-worker",
			Checkpoint: version,
			Status:     "active",
			ExpiresAt:  testNow.Add(time.Hour),
		},
		Checkpoint: version,
		Parameters: map[string]json.RawMessage{
			"output":     json.RawMessage(`"candidate output"`),
			"trace_id":   json.RawMessage(`"trace-001"`),
			"confidence": json.RawMessage(`0.88`),
		},
		Candidate: json.RawMessage(`{"summary":"candidate value","items":[1,2,3]}`),
		Plan:      json.RawMessage(`{"summary":"old plan value","steps":["a","b"]}`),
	}
}

func hasReason(reasons []Reason, code string) bool {
	for _, reason := range reasons {
		if reason.Code == code {
			return true
		}
	}
	return false
}

func TestSubmitAcceptsAndPersistsPayloads(t *testing.T) {
	service, store := newTestService(t)
	seedTask(t, service, "task-active", 1)

	result, err := service.Submit(submission("task-active", 1, ToolVersionCurrent))
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	if result.Handoff.Status != StatusAccepted || !result.Handoff.Compatible {
		t.Fatalf("expected accepted handoff, got %+v", result.Handoff)
	}
	if len(result.Handoff.RejectionReasons) != 0 {
		t.Fatalf("unexpected rejection reasons: %+v", result.Handoff.RejectionReasons)
	}
	if result.Checkpoint.Version != 2 {
		t.Fatalf("checkpoint version = %d, want 2", result.Checkpoint.Version)
	}
	requireJSONEqual(t, result.Checkpoint.Candidate, `{"summary":"candidate value","items":[1,2,3]}`)
	requireJSONEqual(t, result.Checkpoint.Plan, `{"summary":"old plan value","steps":["a","b"]}`)

	reloaded, err := NewStore(store.Path())
	if err != nil {
		t.Fatalf("reload store: %v", err)
	}
	cp, err := reloaded.Checkpoint("task-active")
	if err != nil {
		t.Fatalf("reloaded checkpoint: %v", err)
	}
	if cp.Version != 2 {
		t.Fatalf("persisted checkpoint version = %d, want 2", cp.Version)
	}
	requireJSONEqual(t, cp.Candidate, string(result.Checkpoint.Candidate))
	if got := len(reloaded.Handoffs("", 10)); got != 1 {
		t.Fatalf("persisted handoffs = %d, want 1", got)
	}
}

func TestCompatibleVersionMapsAliases(t *testing.T) {
	service, _ := newTestService(t)
	seedTask(t, service, "task-v1", 1)
	sub := submission("task-v1", 1, ToolVersionCompatible)
	sub.Parameters = map[string]json.RawMessage{
		"result": json.RawMessage(`"v1 output"`),
		"trace":  json.RawMessage(`"v1 trace"`),
		"score":  json.RawMessage(`0.79`),
	}

	result, err := service.Submit(sub)
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	if result.Handoff.Status != StatusAccepted {
		t.Fatalf("status = %q, rejections = %+v", result.Handoff.Status, result.Handoff.RejectionReasons)
	}
	for _, field := range []string{"output", "trace_id", "confidence"} {
		if _, ok := result.Handoff.MappedParameters[field]; !ok {
			t.Errorf("mapped parameters missing %q: %+v", field, result.Handoff.MappedParameters)
		}
	}
}

func TestUnmappableFieldFallsBackAndPreservesValue(t *testing.T) {
	service, _ := newTestService(t)
	seedTask(t, service, "task-map", 1)
	sub := submission("task-map", 1, ToolVersionCurrent)
	sub.Parameters["priority_hint"] = json.RawMessage(`"must-survive"`)

	result, err := service.Submit(sub)
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	if result.Handoff.Status != StatusFallback {
		t.Fatalf("status = %q, want fallback", result.Handoff.Status)
	}
	if !hasReason(result.Handoff.RejectionReasons, "FIELD_UNMAPPABLE") {
		t.Fatalf("missing FIELD_UNMAPPABLE: %+v", result.Handoff.RejectionReasons)
	}
	if result.Handoff.FallbackAgentID != "root-agent" {
		t.Fatalf("fallback agent = %q, want root-agent", result.Handoff.FallbackAgentID)
	}
	if string(result.Handoff.Parameters["priority_hint"]) != `"must-survive"` {
		t.Fatalf("unknown parameter was dropped: %+v", result.Handoff.Parameters)
	}
	if _, ok := result.Handoff.MappedParameters["priority_hint"]; ok {
		t.Fatal("an unmappable field must not appear in mapped parameters")
	}
	if result.Checkpoint.Version != 1 {
		t.Fatalf("rejected result changed checkpoint to %d", result.Checkpoint.Version)
	}
}

func TestRetiredSchemaAndExpiredLeaseDoNotCommit(t *testing.T) {
	service, _ := newTestService(t)
	seedTask(t, service, "task-retired", 1)
	sub := submission("task-retired", 1, ToolVersionDeprecated)
	sub.Parameters = map[string]json.RawMessage{
		"payload": json.RawMessage(`"legacy"`),
	}

	result, err := service.Submit(sub)
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	if result.Handoff.Status != StatusFallback {
		t.Fatalf("status = %q, want fallback", result.Handoff.Status)
	}
	if !hasReason(result.Handoff.RejectionReasons, "TOOL_VERSION_DEPRECATED") {
		t.Fatalf("missing deprecated version reason: %+v", result.Handoff.RejectionReasons)
	}
	if !hasReason(result.Handoff.RejectionReasons, "FIELD_UNMAPPABLE") {
		t.Fatalf("missing unmappable reason: %+v", result.Handoff.RejectionReasons)
	}
	if result.Checkpoint.Version != 1 {
		t.Fatalf("checkpoint moved to %d", result.Checkpoint.Version)
	}

	seedTask(t, service, "task-expired", 1)
	expired := submission("task-expired", 1, ToolVersionCurrent)
	expired.Lease.ExpiresAt = testNow.Add(-time.Minute)
	expiredResult, err := service.Submit(expired)
	if err != nil {
		t.Fatalf("Submit expired: %v", err)
	}
	if !hasReason(expiredResult.Handoff.RejectionReasons, "LEASE_EXPIRED") {
		t.Fatalf("missing expired lease reason: %+v", expiredResult.Handoff.RejectionReasons)
	}
	if expiredResult.Checkpoint.Version != 1 {
		t.Fatalf("expired lease moved checkpoint to %d", expiredResult.Checkpoint.Version)
	}
}

func TestStaleResultCannotOverwriteNewCheckpoint(t *testing.T) {
	service, _ := newTestService(t)
	seedTask(t, service, "task-stale", 1)
	first := submission("task-stale", 1, ToolVersionCurrent)
	firstResult, err := service.Submit(first)
	if err != nil {
		t.Fatalf("first Submit: %v", err)
	}
	if firstResult.Checkpoint.Version != 2 {
		t.Fatalf("first checkpoint = %d, want 2", firstResult.Checkpoint.Version)
	}

	stale := first
	stale.Candidate = json.RawMessage(`{"summary":"stale candidate"}`)
	stale.Plan = json.RawMessage(`{"summary":"stale plan"}`)
	result, err := service.Submit(stale)
	if err != nil {
		t.Fatalf("stale Submit: %v", err)
	}
	if result.Handoff.Status != StatusFallback {
		t.Fatalf("stale status = %q, want fallback", result.Handoff.Status)
	}
	if !hasReason(result.Handoff.RejectionReasons, "STALE_CHECKPOINT") {
		t.Fatalf("missing stale reason: %+v", result.Handoff.RejectionReasons)
	}
	current, err := service.Checkpoint("task-stale")
	if err != nil {
		t.Fatalf("current checkpoint: %v", err)
	}
	if current.Version != 2 {
		t.Fatalf("stale result overwrote checkpoint: version %d", current.Version)
	}
	requireJSONEqual(t, current.Candidate, string(firstResult.Checkpoint.Candidate))
	if !jsonValid(result.Handoff.Candidate) || string(result.Handoff.Candidate) == "" {
		t.Fatal("stale candidate was not retained in the handoff record")
	}
	requireJSONEqual(t, result.Handoff.Candidate, `{"summary":"stale candidate"}`)
}

func TestStoreRejectsCheckpointRegression(t *testing.T) {
	_, store := newTestService(t)
	err := store.WithTx(func(tx *Tx) error {
		return tx.SetCheckpoint(Checkpoint{
			TaskID:  "task-regression",
			Version: 2,
		})
	})
	if err != nil {
		t.Fatalf("seed checkpoint: %v", err)
	}
	err = store.WithTx(func(tx *Tx) error {
		return tx.SetCheckpoint(Checkpoint{
			TaskID:  "task-regression",
			Version: 1,
		})
	})
	if err == nil || !strings.Contains(err.Error(), "would overwrite") {
		t.Fatalf("expected overwrite error, got %v", err)
	}
	if _, err := store.Checkpoint("task-regression"); err != nil {
		t.Fatalf("checkpoint missing after rollback: %v", err)
	}
}

func TestMissingCheckpointProducesFallback(t *testing.T) {
	service, _ := newTestService(t)
	result, err := service.Submit(submission("task-missing", 0, ToolVersionCurrent))
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	if result.Handoff.Status != StatusFallback {
		t.Fatalf("status = %q, want fallback", result.Handoff.Status)
	}
	if !hasReason(result.Handoff.RejectionReasons, "CHECKPOINT_MISSING") {
		t.Fatalf("missing checkpoint reason: %+v", result.Handoff.RejectionReasons)
	}
	if result.Checkpoint.Version != 0 {
		t.Fatalf("unexpected checkpoint: %+v", result.Checkpoint)
	}
}

func requireJSONEqual(t *testing.T, got []byte, want string) {
	t.Helper()
	var gotValue, wantValue any
	if err := json.Unmarshal(got, &gotValue); err != nil {
		t.Fatalf("decode got JSON %q: %v", got, err)
	}
	if err := json.Unmarshal([]byte(want), &wantValue); err != nil {
		t.Fatalf("decode want JSON %q: %v", want, err)
	}
	gotCanonical, _ := json.Marshal(gotValue)
	wantCanonical, _ := json.Marshal(wantValue)
	if string(gotCanonical) != string(wantCanonical) {
		t.Fatalf("JSON mismatch:\n got: %s\nwant: %s", gotCanonical, wantCanonical)
	}
}

func jsonValid(value json.RawMessage) bool {
	return json.Valid(value)
}
