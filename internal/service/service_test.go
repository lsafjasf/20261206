package service

import (
	"testing"

	"arbiter/internal/domain"
	"arbiter/internal/store"
)

func newTestService(t *testing.T) (*Service, *store.Store) {
	t.Helper()
	st, err := store.New(t.TempDir())
	if err != nil {
		t.Fatalf("store.New: %v", err)
	}
	return New(st), st
}

func TestContradictionKeepsBothPositionsAndStatuses(t *testing.T) {
	svc, _ := newTestService(t)

	item, contradiction, err := svc.IngestMockContradiction("claim-1", "cite-1", "v3")
	if err != nil {
		t.Fatalf("ingest: %v", err)
	}
	if len(item.Judgments) != 2 {
		t.Fatalf("expected 2 retained judgments, got %d", len(item.Judgments))
	}
	if item.State != domain.StateConflicted {
		t.Fatalf("expected conflicted state, got %s", item.State)
	}
	if item.ProcessingStatus != domain.ProcConflicted {
		t.Fatalf("expected conflicted processing status, got %s", item.ProcessingStatus)
	}
	if len(contradiction.Positions) != 2 {
		t.Fatalf("mock must return two contradictory positions")
	}
	seenStatuses := map[domain.ProcessingStatus]bool{}
	for _, j := range item.Judgments {
		seenStatuses[j.ProcessingStatus] = true
		if len(j.Sources) == 0 {
			t.Fatalf("each judgment must retain its source")
		}
	}
	if !seenStatuses[domain.ProcReceived] || !seenStatuses[domain.ProcConflicted] {
		t.Fatalf("both processing statuses must be retained, got %v", seenStatuses)
	}
}

func TestDecisionDissentRollbackAndReopen(t *testing.T) {
	svc, _ := newTestService(t)
	key := domain.ChainKey{ClaimID: "claim-9", CitationID: "cite-9", AnnotationVer: "v1"}

	session, err := svc.CreateSession(CreateSessionRequest{AnnotatorID: "ann-1"})
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	if _, _, err := svc.AddStep(AddStepRequest{
		SessionID: session.ID,
		Items: []SubmittedItemInput{{
			Key:      key,
			Citation: domain.Citation{ID: "cite-9", Source: "src-a"},
			Verdict:  domain.VerdictSupports,
			Reason:   "first pass",
			Sources:  []string{"src-a"},
		}},
	}); err != nil {
		t.Fatalf("add step: %v", err)
	}

	decided, err := svc.Decide(DecideRequest{
		Key: key, ArbiterID: "arb-1", Outcome: domain.VerdictSupports, Reason: "accept",
	})
	if err != nil {
		t.Fatalf("decide: %v", err)
	}
	if decided.State != domain.StateDecided || decided.Decision == nil {
		t.Fatalf("item should be decided")
	}
	firstDecisionID := decided.Decision.ID

	if _, err := svc.Dissent(DissentRequest{
		Key: key, AnnotatorID: "ann-2", Verdict: domain.VerdictRefutes, Reason: "disagree",
	}); err != nil {
		t.Fatalf("dissent: %v", err)
	}

	// 仲裁完成后才到的新证据：只能重开，历史理由保留。
	if _, _, err := svc.AddStep(AddStepRequest{
		SessionID: session.ID,
		Items: []SubmittedItemInput{{
			Key: key, Citation: domain.Citation{ID: "cite-9", Source: "src-b"},
			Verdict: domain.VerdictRefutes, Reason: "late evidence", Sources: []string{"src-b"},
		}},
	}); err != nil {
		t.Fatalf("late step: %v", err)
	}
	reopened, err := svc.GetItem(key)
	if err != nil {
		t.Fatalf("get item: %v", err)
	}
	if reopened.State != domain.StateReopened {
		t.Fatalf("expected reopened, got %s", reopened.State)
	}
	if reopened.Decision == nil || reopened.Decision.ID != firstDecisionID {
		t.Fatalf("historical decision must remain in place after reopen")
	}
	late := reopened.Judgments[len(reopened.Judgments)-1]
	if late.ProcessingStatus != domain.ProcQuarantined {
		t.Fatalf("late evidence must be quarantined, got %s", late.ProcessingStatus)
	}

	// 再次决定：旧决定进入历史，不被覆盖。
	redecided, err := svc.Decide(DecideRequest{
		Key: key, ArbiterID: "arb-1", Outcome: domain.VerdictRefutes, Reason: "reversed",
	})
	if err != nil {
		t.Fatalf("redecide: %v", err)
	}
	if len(redecided.DecisionHistory) != 1 || redecided.DecisionHistory[0].ID != firstDecisionID {
		t.Fatalf("previous decision must be kept in history")
	}

	// 回退到最近回退点，旧状态/决定恢复，但判断与异议仍在。
	rbID := redecided.RollbackPoints[len(redecided.RollbackPoints)-1].ID
	rolledBack, err := svc.Rollback(RollbackRequest{
		Key: key, RollbackPointID: rbID, Reason: "review request",
	})
	if err != nil {
		t.Fatalf("rollback: %v", err)
	}
	if rolledBack.Decision == nil || rolledBack.Decision.ID != firstDecisionID {
		t.Fatalf("rollback must restore previous decision")
	}
	if len(rolledBack.Judgments) != 2 || len(rolledBack.Dissents) != 1 {
		t.Fatalf("rollback must retain judgments and dissents")
	}

	outbox := svc.ListOutbox()
	kinds := map[domain.OutboxKind]int{}
	for _, entry := range outbox {
		kinds[entry.Kind]++
		if entry.OldValue == nil {
			t.Fatalf("outbox entry %s must carry old value", entry.Kind)
		}
	}
	for _, want := range []domain.OutboxKind{domain.OutboxDecision, domain.OutboxDissent, domain.OutboxReopen, domain.OutboxRollback} {
		if kinds[want] == 0 {
			t.Fatalf("expected outbox kind %s", want)
		}
	}
}

func TestComparisonAndPersistence(t *testing.T) {
	svc, st := newTestService(t)
	key := domain.ChainKey{ClaimID: "claim-2", CitationID: "cite-2", AnnotationVer: "v2"}

	session, _ := svc.CreateSession(CreateSessionRequest{AnnotatorID: "ann-1"})
	_, comparison, err := svc.AddStep(AddStepRequest{
		SessionID: session.ID,
		Items: []SubmittedItemInput{{
			Key: key, Citation: domain.Citation{ID: "cite-2"},
			Verdict: domain.VerdictSupports, Reason: "r1",
		}},
	})
	if err != nil {
		t.Fatalf("step one: %v", err)
	}
	if len(comparison.Items) != 1 {
		t.Fatalf("expected one compared item")
	}
	if _, err := svc.Decide(DecideRequest{
		Key: key, ArbiterID: "arb-1", Outcome: domain.VerdictSupports, Reason: "ok",
	}); err != nil {
		t.Fatalf("decide: %v", err)
	}

	restored, err := store.New(st.Dir())
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	svc2 := New(restored)
	item, err := svc2.GetItem(key)
	if err != nil {
		t.Fatalf("persisted item missing: %v", err)
	}
	if len(item.Judgments) != 1 || item.Judgments[0].Reason != "r1" {
		t.Fatalf("persisted judgment mismatch")
	}
	if len(svc2.ListOutbox()) == 0 {
		t.Fatalf("outbox should persist across restart")
	}
}
