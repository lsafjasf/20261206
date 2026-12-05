package mocksource

import (
	"testing"
	"time"

	"eventwake/domain"
)

func TestBurstProducesDuplicatesAndRetainsFields(t *testing.T) {
	now := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	src := New(func() time.Time { return now })
	src.Subscribe(Subscription{TenantID: "t-a", AgentID: "a1", Priority: domain.PriorityHigh, Risk: domain.RiskHigh})
	src.Subscribe(Subscription{TenantID: "t-b", AgentID: "a2", Priority: domain.PriorityLow, Risk: domain.RiskLow})

	// duplicates=1 表示每个订阅者收到 1 次原始通知 + 1 次重复通知。
	batch := src.Burst("evt-1", domain.PriorityHigh, domain.RiskHigh, 1)
	if len(batch) != 4 {
		t.Fatalf("notifications = %d, want 4", len(batch))
	}

	seen := map[string]int{}
	for _, n := range batch {
		if n.Source != SourceName || n.Event.Source != SourceName {
			t.Fatalf("source not retained: %+v", n)
		}
		if n.Event.Version != 1 || n.Event.ID != "evt-1" {
			t.Fatalf("event id/version not retained: %+v", n.Event)
		}
		seen[n.DedupKey()]++
	}
	for key, count := range seen {
		if count != 2 {
			t.Fatalf("key %s received %d times, want 2 (original + duplicate)", key, count)
		}
	}
}

func TestSubscriptionRegistry(t *testing.T) {
	src := New(time.Now)
	src.Subscribe(Subscription{TenantID: "t-a", AgentID: "a1"})
	if !src.IsSubscribed("t-a", "a1") {
		t.Fatal("expected subscribed")
	}
	src.Unsubscribe("t-a", "a1")
	if src.IsSubscribed("t-a", "a1") {
		t.Fatal("expected unsubscribed")
	}
}

func TestStreamDeliversAll(t *testing.T) {
	now := time.Now()
	src := New(func() time.Time { return now })
	src.Subscribe(Subscription{TenantID: "t-a", AgentID: "a1"})
	batch := src.Burst("evt-9", domain.PriorityLow, domain.RiskLow, 0)

	ch := make(chan domain.Notification, len(batch))
	src.Stream(ch, batch)
	close(ch)
	got := 0
	for range ch {
		got++
	}
	if got != len(batch) {
		t.Fatalf("streamed = %d, want %d", got, len(batch))
	}
}
