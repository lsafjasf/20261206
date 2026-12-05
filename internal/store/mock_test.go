package store_test

import (
	"testing"

	"actionaudit/internal/model"
	"actionaudit/internal/store"
)

func validDataset() store.MockDataset {
	plan := model.Plan{
		ID:      "PLAN-V",
		TaskID:  "TASK-V",
		Version: "v1",
		Steps: []model.PlanStep{{
			ID: "S1", Tool: "repo.read", Capability: "filesystem.read", Scope: "workspace",
			Params: map[string]any{"path": "a.go"}, Rationale: "读取",
		}},
	}
	model.NormalizePlan(&plan)
	run := model.Run{
		RunNo:    1,
		TaskID:   plan.TaskID,
		PlanID:   plan.ID,
		PlanHash: plan.Hash,
		Status:   model.RunFailed,
		Steps: []model.RunStep{{
			StepID: "S1", Tool: "repo.read", Capability: "filesystem.read", Scope: "workspace",
			Params: map[string]any{"path": "a.go"},
		}},
		Failures: []model.Failure{{RunNo: 1, Code: "read_failed", StepID: "S1", Message: "读取失败"}},
	}
	return store.MockDataset{Plans: []model.Plan{plan}, Runs: []model.Run{run}}
}

func TestVerifyMockAcceptsConsistentDataset(t *testing.T) {
	report := store.VerifyMock(validDataset())
	if !report.OK || !report.RunNumberUnique || !report.FailureRecordsOK {
		t.Fatalf("valid dataset rejected: %#v", report)
	}
	if len(report.FailureChecks) != 1 || !report.FailureChecks[0].OK {
		t.Fatalf("failure check missing or failed: %#v", report.FailureChecks)
	}
}

func TestVerifyMockRejectsDuplicateRunNumbers(t *testing.T) {
	dataset := validDataset()
	duplicate := dataset.Runs[0]
	duplicate.Failures = nil
	duplicate.Status = model.RunSuccess
	dataset.Runs = append(dataset.Runs, duplicate)
	report := store.VerifyMock(dataset)
	if report.OK || report.RunNumberUnique {
		t.Fatalf("duplicate run number accepted: %#v", report)
	}
	if len(report.DuplicateRunNumbers) == 0 || report.DuplicateRunNumbers[0] != 1 {
		t.Fatalf("duplicate run number not reported: %#v", report.DuplicateRunNumbers)
	}
}

func TestVerifyMockRejectsFailedRunWithoutFailureRecord(t *testing.T) {
	dataset := validDataset()
	dataset.Runs[0].Failures = nil
	report := store.VerifyMock(dataset)
	if report.OK || report.FailureRecordsOK {
		t.Fatalf("failed run without failure record accepted: %#v", report)
	}
	if len(report.FailureChecks) != 1 || report.FailureChecks[0].Message == "" {
		t.Fatalf("missing failure diagnostics: %#v", report.FailureChecks)
	}
}

func TestVerifyMockRejectsFailureWithWrongRunNumber(t *testing.T) {
	dataset := validDataset()
	dataset.Runs[0].Failures[0].RunNo = 99
	report := store.VerifyMock(dataset)
	if report.OK {
		t.Fatalf("failure with wrong run number accepted: %#v", report)
	}
}
