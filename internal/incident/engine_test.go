package incident

import (
	"testing"
	"time"
)

func baseTime() time.Time { return time.Date(2026, 11, 25, 10, 0, 0, 0, time.UTC) }

func fixtureCases() []IncidentCase {
	now := baseTime()
	return []IncidentCase{
		{
			ID: "C-POOL", Service: "payments-api", ServiceVersion: "1.8.2",
			Interface: "POST /v1/charge", OccurredAt: now.AddDate(0, -1, 0),
			Symptoms: []Symptom{
				{Code: "SVC_TIMEOUT"}, {Code: "DB_POOL_EXHAUSTED"},
			},
			RootCause: RootCause{Summary: "连接池耗尽", Confirmed: true},
			Lease: &LeaseRef{
				ResourceID: "res-db-1", Status: "active",
				LeasedAt: now.Add(-2 * time.Hour), ExpiresAt: now.Add(2 * time.Hour),
			},
			Failures: []FailureRecord{{ID: "FR-1", ResourceID: "res-db-1", Kind: "lease-acquire-timeout"}},
			Source:   SourceSnapshot{URI: "kb/C-POOL", Hash: "h1"},
		},
		{
			ID: "C-LEASE", Service: "payments-api", ServiceVersion: "1.8.5",
			Interface: "POST /v1/charge", OccurredAt: now.AddDate(0, 0, -20),
			Symptoms:  []Symptom{{Code: "SVC_TIMEOUT"}, {Code: "LEASE_EXPIRED"}},
			RootCause: RootCause{Summary: "租约过期", Confirmed: true},
			Lease: &LeaseRef{
				ResourceID: "res-cred-1", Status: "expired",
				LeasedAt:  now.AddDate(0, 0, -22),
				ExpiresAt: now.AddDate(0, 0, -20).Add(-20 * time.Minute),
			},
			Failures: []FailureRecord{{ID: "FR-2", ResourceID: "res-cred-1", Kind: "lease-expired"}},
			Source:   SourceSnapshot{URI: "kb/C-LEASE", Hash: "h2"},
		},
		{
			ID: "C-V2", Service: "payments-api", ServiceVersion: "2.1.0",
			Interface: "POST /v2/charge", OccurredAt: now.AddDate(0, 0, -40),
			Symptoms:  []Symptom{{Code: "SVC_TIMEOUT"}, {Code: "CONTRACT_MISMATCH"}},
			RootCause: RootCause{Summary: "契约破坏性变更", Confirmed: true},
			Lease: &LeaseRef{
				ResourceID: "res-gw-1", Status: "active",
				LeasedAt: now.Add(-time.Hour), ExpiresAt: now.Add(time.Hour),
			},
			Source: SourceSnapshot{URI: "kb/C-V2", Hash: "h3"},
		},
		{
			ID: "C-OLD", Service: "payments-api", ServiceVersion: "0.9.7",
			Interface: "POST /v0/charge", OccurredAt: now.AddDate(-1, 0, 0),
			Symptoms:   []Symptom{{Code: "SVC_TIMEOUT"}},
			RootCause:  RootCause{Summary: "旧内核缺陷", Confirmed: true},
			Source:     SourceSnapshot{URI: "kb/C-OLD", Hash: "h4"},
			Deprecated: true,
		},
	}
}

func searchReq(missingLog bool) SearchRequest {
	req := SearchRequest{
		EventID: "EVT-1", Service: "payments-api", ServiceVersion: "1.8.2",
		Interface: "POST /v1/charge", OccurredAt: baseTime(),
		TimeWindowDays: 90,
		Symptoms: []Symptom{
			{Code: "SVC_TIMEOUT"}, {Code: "DB_POOL_EXHAUSTED"},
		},
		RequiredLogs: []string{"db.slow.log", "lease.audit.log"},
		ResourceID:   "res-db-1",
	}
	if !missingLog {
		req.AvailableLogs = []string{"db.slow.log", "lease.audit.log"}
	}
	return req
}

func TestMatchGroupsAndCounters(t *testing.T) {
	engine := NewEngine()
	result, matches := engine.Match(searchReq(false), fixtureCases())

	if len(matches) == 0 {
		t.Fatal("应当至少匹配到一个相似案例")
	}
	if matches[0].CaseID != "C-POOL" {
		t.Errorf("综合分最高应为 C-POOL，实际 %s", matches[0].CaseID)
	}
	if !matches[0].RootCauseTransferable {
		t.Error("同版本案例应标记根因可迁移性评估为 true（仍需人工确认）")
	}
	if len(result.Groups) == 0 {
		t.Fatal("应当按服务接口分组")
	}
	var foundDeprecated bool
	for _, g := range result.Groups {
		for _, m := range g.Matches {
			if m.CaseID == "C-OLD" {
				foundDeprecated = true
			}
		}
	}
	if foundDeprecated {
		t.Error("已废弃案例不应参与匹配")
	}

	counterIDs := map[string]bool{}
	for _, c := range result.CounterExamples {
		counterIDs[c.CaseID] = true
	}
	if !counterIDs["C-V2"] {
		t.Error("跨大版本的 C-V2 应作为反例，防止根因直接套用")
	}
	if !counterIDs["C-LEASE"] {
		t.Error("同症不同根因的 C-LEASE 应作为反例")
	}

	pool := findMatch(matches, "C-POOL")
	if pool.LeaseCheck == nil || !pool.LeaseCheck.LeaseConsistent {
		t.Error("C-POOL 租约在事件时间应保持一致")
	}
	if len(pool.LeaseCheck.FailureRecords) != 1 || pool.LeaseCheck.FailureRecords[0] != "FR-1" {
		t.Error("C-POOL 应核对到失败记录 FR-1")
	}
	leaseCase := findMatch(matches, "C-LEASE")
	if leaseCase != nil && (leaseCase.LeaseCheck == nil || !leaseCase.LeaseCheck.ExpiredAtEventTime) {
		t.Error("C-LEASE 应识别为案例发生时租约已过期")
	}
}

func TestEvidenceGateNeverConfirmsRootCause(t *testing.T) {
	engine := NewEngine()

	insufficient, _ := engine.Match(searchReq(true), fixtureCases())
	if insufficient.Evidence.RootCauseConfirmed {
		t.Fatal("任何情况下系统都不应自动确认根因")
	}
	if insufficient.Evidence.Confidence != "low" || len(insufficient.Evidence.MissingLogs) != 2 {
		t.Errorf("缺日志时应为 low 并列出缺失日志，实际 %+v", insufficient.Evidence)
	}
	if len(insufficient.RecommendedSteps) == 0 {
		t.Error("证据不足时应给出排查步骤")
	}

	sufficient, _ := engine.Match(searchReq(false), fixtureCases())
	if sufficient.Evidence.RootCauseConfirmed {
		t.Fatal("即使日志齐全也不得自动确认根因")
	}
	if sufficient.Evidence.Confidence != "medium" {
		t.Errorf("日志齐全时置信度应为 medium，实际 %s", sufficient.Evidence.Confidence)
	}
}

func TestMismatchFlagDownweightsCase(t *testing.T) {
	req := searchReq(false)
	engine := NewEngine()
	_, before := engine.Match(req, fixtureCases())
	topBefore := before[0].Score.Total

	engine.MarkMismatch("C-POOL")
	_, after := engine.Match(req, fixtureCases())
	pool := findMatch(after, "C-POOL")
	if pool == nil {
		t.Fatal("误匹配标记不应直接删除案例，而应降权保留")
	}
	if !pool.MismatchFlagged {
		t.Error("被标记案例应在结果中携带误匹配标记")
	}
	if pool.Score.Total >= topBefore {
		t.Errorf("降权后分数应下降: before=%.2f after=%.2f", topBefore, pool.Score.Total)
	}
}

func TestCrossInterfaceOnlyCounter(t *testing.T) {
	engine := NewEngine()
	req := searchReq(false)
	req.Interface = "POST /v2/charge"
	req.ServiceVersion = "2.1.0"
	result, matches := engine.Match(req, fixtureCases())

	for _, m := range matches {
		if m.Interface != "POST /v2/charge" {
			t.Errorf("匹配分组只应包含请求接口，混入 %s(%s)", m.CaseID, m.Interface)
		}
	}
	counterIDs := map[string]bool{}
	for _, c := range result.CounterExamples {
		counterIDs[c.CaseID] = true
	}
	if !counterIDs["C-POOL"] {
		t.Error("跨接口的同症案例应作为反例出现，提示接口语义不可类比")
	}
}

func findMatch(matches []CaseMatch, id string) *CaseMatch {
	for i := range matches {
		if matches[i].CaseID == id {
			return &matches[i]
		}
	}
	return nil
}
