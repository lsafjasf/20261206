package runner

import (
	"testing"
	"time"

	"regressionselector/internal/catalog"
	"regressionselector/internal/domain"
	"regressionselector/internal/mock"
)

func fixtures() ([]domain.Sample, []catalog.Token) {
	samples := []domain.Sample{
		{
			ID: "SEC-1", Component: "auth", Category: "security", Security: true,
			StablePaths:       []string{"data.decision"},
			AllowedDriftPaths: []string{"meta.model_id", "meta.prompt_hash"},
			ExpectStatus:      200,
		},
		{
			ID: "FUN-1", Component: "model", Category: "functional",
			StablePaths:       []string{"data.ok"},
			AllowedDriftPaths: []string{"meta.model_id", "meta.prompt_hash"},
			ExpectStatus:      200,
		},
	}
	tokens := []catalog.Token{
		{Token: "ok", Role: "tester", Scopes: []string{"run"}, Active: true},
		{Token: "ro", Role: "viewer", Scopes: []string{"read"}, Active: true},
	}
	return samples, tokens
}

func selection() *domain.SelectionResult {
	return &domain.SelectionResult{
		ChangeID:      "C1",
		SelectedIDs:   []string{"SEC-1", "FUN-1"},
		SkippedIDs:    nil,
		SecurityTotal: 1,
		SelectedCount: 2,
		Reasons: []domain.SelectionReason{
			{SampleID: "SEC-1", Selected: true, Security: true, Reasons: []domain.ReasonCode{domain.ReasonSecurityMandatory}},
			{SampleID: "FUN-1", Selected: true, Reasons: []domain.ReasonCode{domain.ReasonChangedField}},
		},
	}
}

func change() domain.ChangeRequest {
	return domain.ChangeRequest{
		ChangeID: "C1", PromptBefore: "a", PromptAfter: "b",
		ModelBefore: "m1", ModelAfter: "m2",
	}
}

func TestExcludedNeverMarkedPassed(t *testing.T) {
	samples, tokens := fixtures()
	server := mock.New(tokens, nil)
	clock := time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)
	r := New(server, samples, func() time.Time { return clock })

	sel := selection()
	sel.SkippedIDs = []string{"FUN-9"}
	sel.Exclusions = []domain.Exclusion{{SampleID: "FUN-9", Reason: "no_signal", Security: false}}
	samples = append(samples, domain.Sample{ID: "FUN-9", Component: "billing", Category: "billing"})
	r = New(server, samples, func() time.Time { return clock })

	report := r.Execute("ok", change(), sel)
	for _, record := range report.Records {
		if record.Skipped && record.Status == domain.StatusPassed {
			t.Fatalf("跳过样本 %s 不得显示为通过", record.SampleID)
		}
		if record.Skipped && record.Ran {
			t.Fatalf("跳过样本 %s 不应被执行", record.SampleID)
		}
	}
}

func TestAuthDeniedNotRunAndHasEvidence(t *testing.T) {
	samples, tokens := fixtures()
	server := mock.New(tokens, nil)
	clock := time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)
	r := New(server, samples, func() time.Time { return clock })

	report := r.Execute("ro", change(), selection())
	for _, record := range report.Records {
		if record.Status != domain.StatusAuthDenied {
			t.Fatalf("只读令牌下期望 auth_denied，样本 %s 实际=%s", record.SampleID, record.Status)
		}
		if record.Ran {
			t.Fatalf("权限被拒的样本 %s 不应标记为已运行", record.SampleID)
		}
		if record.Snapshot == nil || record.Snapshot.Permission.Authorized || record.Snapshot.Permission.HTTPStatus == 0 {
			t.Fatalf("权限拒绝必须留下证据，样本 %s", record.SampleID)
		}
	}
}

func TestHappyPathProducesSnapshots(t *testing.T) {
	samples, tokens := fixtures()
	server := mock.New(tokens, nil)
	clock := time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)
	r := New(server, samples, func() time.Time { return clock })

	report := r.Execute("ok", change(), selection())
	if len(report.Snapshots) != 2 {
		t.Fatalf("应为两条入选样本生成快照，实际=%d", len(report.Snapshots))
	}
	for _, record := range report.Records {
		if record.Status != domain.StatusPassed {
			t.Fatalf("正常路径应全部通过，%s=%s", record.SampleID, record.Status)
		}
		if !record.Snapshot.Permission.Authorized {
			t.Fatalf("运行证据必须包含成功的权限校验")
		}
	}
}
