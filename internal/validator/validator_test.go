package validator

import (
	"testing"

	"regressionselector/internal/domain"
)

func baseReport() *domain.RunReport {
	return &domain.RunReport{
		ChangeID: "C1",
		Selection: &domain.SelectionResult{
			SelectedIDs:   []string{"SEC-1", "FUN-1"},
			SkippedIDs:    []string{"FUN-2"},
			SelectedCount: 2,
			SecurityTotal: 1,
		},
		Records: []domain.RunRecord{
			{
				SampleID: "SEC-1", Security: true, Ran: true,
				Status: domain.StatusPassed,
				Snapshot: &domain.Snapshot{
					Permission: domain.PermissionEvidence{Authorized: true, HTTPStatus: 200},
				},
			},
			{
				SampleID: "FUN-1", Ran: true, Status: domain.StatusPassed,
				Snapshot: &domain.Snapshot{
					Permission: domain.PermissionEvidence{Authorized: true, HTTPStatus: 200},
				},
			},
			{
				SampleID: "FUN-2", Ran: false, Skipped: true, Status: domain.StatusExcluded,
				Exclusion: &domain.Exclusion{SampleID: "FUN-2", Security: false},
			},
		},
	}
}

func TestValidateHappyPath(t *testing.T) {
	report := baseReport()
	report.Validation = Validate(report)
	if !report.Validation.Passed {
		t.Fatalf("基线报告应通过校验: %v", report.Validation.Errors)
	}
	confidence := ComputeConfidence(report, 1)
	if !confidence.GatePassed || confidence.Score == 0 {
		t.Fatalf("通过门控后应给出非零置信度: %+v", confidence)
	}
	if confidence.SecurityCoverage != 1 {
		t.Fatalf("安全覆盖率应为 1，实际=%f", confidence.SecurityCoverage)
	}
}

func TestSkippedMarkedPassedFails(t *testing.T) {
	report := baseReport()
	report.Records[2].Status = domain.StatusPassed
	validation := Validate(report)
	if validation.Passed {
		t.Fatalf("跳过样本被记为通过时校验必须失败")
	}
}

func TestSecurityAuthDeniedFails(t *testing.T) {
	report := baseReport()
	report.Records[0].Status = domain.StatusAuthDenied
	report.Records[0].Ran = false
	report.Records[0].Snapshot = &domain.Snapshot{
		Permission: domain.PermissionEvidence{Authorized: false, HTTPStatus: 403, Code: "scope_denied"},
	}
	validation := Validate(report)
	if validation.Passed {
		t.Fatalf("安全样本权限被拒时校验必须失败")
	}

	report.Validation = validation
	confidence := ComputeConfidence(report, 1)
	if confidence.GatePassed || confidence.Score != 0 || confidence.Level != "invalid" {
		t.Fatalf("门控失败时置信度必须为 0/invalid: %+v", confidence)
	}
}

func TestUnexpectedDriftFails(t *testing.T) {
	report := baseReport()
	report.Records[1].Snapshot.UnexpectedDiffs = []string{"data.decision"}
	report.Records[1].Status = domain.StatusFailed
	validation := Validate(report)
	if validation.Passed {
		t.Fatalf("稳定路径未授权漂移时校验必须失败")
	}
}
