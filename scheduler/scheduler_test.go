package scheduler

import (
	"path/filepath"
	"testing"
	"time"

	"eventwake/domain"
	"eventwake/store"
)

type reg map[string]bool

func (r reg) IsSubscribed(tenant, agent string) bool { return r[tenant+"|"+agent] }

func testClock() (Clock, *time.Time) {
	t0 := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	cur := t0
	return func() time.Time { return cur }, &cur
}

func notif(id, tenant, agent string, p domain.Priority, risk domain.RiskLevel, at time.Time) domain.Notification {
	return domain.Notification{
		ID:     "ntf-" + id,
		Source: "local-mock",
		Event: domain.Event{
			ID: id, Source: "local-mock", TenantID: tenant, AgentID: agent,
			Priority: p, Risk: risk, Version: 1, OccurredAt: at,
		},
		ReceivedAt: at,
	}
}

func newTestScheduler(t *testing.T) (*Scheduler, Clock, *time.Time) {
	t.Helper()
	clock, cur := testClock()
	cfg := Config{TenantQuota: 1, QuotaWindow: 30 * time.Second, StarveAfter: 30 * time.Second, MaxTTL: 120 * time.Second}
	st := store.New(filepath.Join(t.TempDir(), "data"))
	return New(cfg, clock, st, NewEvidenceLog(filepath.Join(t.TempDir(), "evidence.jsonl"))), clock, cur
}

func TestEnqueueDedup(t *testing.T) {
	sch, clock, _ := newTestScheduler(t)
	at := clock()
	n := notif("e1", "t-a", "a1", domain.PriorityHigh, domain.RiskHigh, at)

	if _, err := sch.Enqueue(n); err != nil {
		t.Fatalf("first enqueue: %v", err)
	}
	if _, err := sch.Enqueue(n); err != ErrDuplicate {
		t.Fatalf("expected ErrDuplicate, got %v", err)
	}
	if sch.Depth() != 1 {
		t.Fatalf("depth = %d, want 1", sch.Depth())
	}
}

func TestRiskOrderingForHighPriority(t *testing.T) {
	sch, clock, _ := newTestScheduler(t)
	at := clock()
	_, _ = sch.Enqueue(notif("low-risk", "t-a", "a1", domain.PriorityHigh, domain.RiskLow, at))
	_, _ = sch.Enqueue(notif("high-risk", "t-b", "a2", domain.PriorityHigh, domain.RiskHigh, at))

	order := sch.SnapshotOrder()
	if order[0].EventID != "high-risk" || order[1].EventID != "low-risk" {
		t.Fatalf("risk order = %s, %s; want high-risk first", order[0].EventID, order[1].EventID)
	}
}

func TestTenantQuotaBalancing(t *testing.T) {
	sch, clock, _ := newTestScheduler(t)
	at := clock()
	// 同一租户两条高风险、另一租户一条低风险，配额=1 时低风险租户应在第二轮前获得机会。
	_, _ = sch.Enqueue(notif("e1", "t-a", "a1", domain.PriorityHigh, domain.RiskHigh, at))
	_, _ = sch.Enqueue(notif("e2", "t-a", "a2", domain.PriorityHigh, domain.RiskHigh, at))
	_, _ = sch.Enqueue(notif("e3", "t-b", "a3", domain.PriorityHigh, domain.RiskHigh, at))

	first, ok := sch.Next()
	if !ok || first.TenantID != "t-a" {
		t.Fatalf("first wake = %v ok=%v, want t-a", first, ok)
	}
	second, ok := sch.Next()
	if !ok || second.TenantID != "t-b" {
		t.Fatalf("second wake = %v ok=%v, want t-b (t-a quota exhausted)", second, ok)
	}
	// 两个租户配额都耗尽，Next 应返回 false 而不是无限占用。
	if _, ok := sch.Next(); ok {
		t.Fatal("expected Next=false when all quota exhausted")
	}
}

func TestLowPriorityStarvationPromotion(t *testing.T) {
	sch, clock, cur := newTestScheduler(t)
	at := clock()
	_, _ = sch.Enqueue(notif("low", "t-a", "a1", domain.PriorityLow, domain.RiskLow, at))
	_, _ = sch.Enqueue(notif("high", "t-b", "a2", domain.PriorityHigh, domain.RiskHigh, at))

	// 未越过饥饿阈值：高优先级在前。
	if order := sch.SnapshotOrder(); order[0].EventID != "high" {
		t.Fatalf("before starvation, head = %s, want high", order[0].EventID)
	}

	*cur = cur.Add(31 * time.Second)
	order := sch.SnapshotOrder()
	if order[0].EventID != "low" {
		t.Fatalf("after starvation threshold, head = %s, want starved low first", order[0].EventID)
	}
	req, ok := sch.Next()
	if !ok || req.EventID != "low" {
		t.Fatalf("expected starved low request woken first, got %v ok=%v", req, ok)
	}
}

func TestRecoverRevalidation(t *testing.T) {
	sch, clock, _ := newTestScheduler(t)
	at := clock()
	_, _ = sch.Enqueue(notif("valid", "t-a", "a1", domain.PriorityHigh, domain.RiskHigh, at))
	_, _ = sch.Enqueue(notif("stale", "t-b", "a2", domain.PriorityHigh, domain.RiskLow, at))
	// 手工构造一条已超过 TTL 的旧请求，模拟离线期间过期。
	old := notif("expired", "t-c", "a3", domain.PriorityHigh, domain.RiskLow, at.Add(-121*time.Second))
	expReq := domain.WakeRequest{
		ID: "wake-expired-a3", EventID: "expired", Source: old.Source,
		TenantID: "t-c", AgentID: "a3", Priority: old.Event.Priority, Risk: old.Event.Risk,
		Version: 1, Status: domain.StatusQueued,
		EnqueuedAt: at.Add(-121 * time.Second), ExpiresAt: at.Add(-time.Second),
	}
	pending, err := sch.st.LoadPending()
	if err != nil {
		t.Fatalf("load pending: %v", err)
	}
	if err := sch.st.SavePending(append(pending, expReq)); err != nil {
		t.Fatalf("seed expired request: %v", err)
	}

	// t-b|a2 的订阅已撤销 -> stale；t-c|a3 已过期；仅 t-a|a1 有效。
	registry := reg{"t-a|a1": true, "t-c|a3": true}
	outcome, err := sch.Recover(registry)
	if err != nil {
		t.Fatalf("recover: %v", err)
	}
	if len(outcome.Revalidated) != 1 || outcome.Revalidated[0].EventID != "valid" {
		t.Fatalf("revalidated = %+v, want only valid", outcome.Revalidated)
	}
	reasons := map[string]domain.Status{}
	for _, rj := range outcome.Rejected {
		reasons[rj.Request.EventID] = rj.Status
	}
	if reasons["stale"] != domain.StatusStale {
		t.Fatalf("stale request status = %s", reasons["stale"])
	}
	if reasons["expired"] != domain.StatusExpired {
		t.Fatalf("expired request status = %s", reasons["expired"])
	}
	if sch.Depth() != 1 {
		t.Fatalf("depth after recover = %d, want 1", sch.Depth())
	}
}

func TestRecoverRejectsStaleWhenSubscriptionGone(t *testing.T) {
	sch, clock, _ := newTestScheduler(t)
	at := clock()
	_, _ = sch.Enqueue(notif("e1", "t-a", "a1", domain.PriorityHigh, domain.RiskHigh, at))

	outcome, err := sch.Recover(reg{}) // 所有订阅均已失效
	if err != nil {
		t.Fatalf("recover: %v", err)
	}
	if len(outcome.Rejected) != 1 || outcome.Rejected[0].Status != domain.StatusStale {
		t.Fatalf("expected one stale rejection, got %+v", outcome.Rejected)
	}
}

func TestBacklogStats(t *testing.T) {
	sch, clock, cur := newTestScheduler(t)
	at := clock()
	_, _ = sch.Enqueue(notif("h1", "t-a", "a1", domain.PriorityHigh, domain.RiskHigh, at))
	_, _ = sch.Enqueue(notif("l1", "t-b", "a2", domain.PriorityLow, domain.RiskLow, at))
	*cur = cur.Add(10 * time.Second)

	b := sch.ComputeBacklog()
	if b.Total != 2 || b.HighPriority != 1 || b.LowPriority != 1 {
		t.Fatalf("backlog counts wrong: %+v", b)
	}
	if b.OldestWaitMillis != 10000 {
		t.Fatalf("oldest wait = %d, want 10000", b.OldestWaitMillis)
	}
}
