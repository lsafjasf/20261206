package snapshot

import (
	"path/filepath"
	"testing"
	"time"

	"eventwake/scheduler"
)

func backlog(total int, oldestWait time.Duration, at time.Time) scheduler.Backlog {
	return scheduler.Backlog{At: at, Total: total, OldestWaitMillis: oldestWait.Milliseconds(), ByTenant: map[string]int{"t-a": total}}
}

func TestRecordKeepsPreviousValues(t *testing.T) {
	at := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	rec := NewRecorder(filepath.Join(t.TempDir(), "snap.json"), Thresholds{
		MaxBacklog: 2,
		MaxWait:    20 * time.Second,
	})

	first, err := rec.Record(backlog(1, 5*time.Second, at))
	if err != nil {
		t.Fatalf("first record: %v", err)
	}
	if first.Degrade.Active || first.Previous != nil {
		t.Fatalf("first snapshot should be healthy with no previous: %+v", first)
	}

	second, err := rec.Record(backlog(3, 25*time.Second, at.Add(time.Second)))
	if err != nil {
		t.Fatalf("second record: %v", err)
	}
	if !second.Degrade.Active {
		t.Fatal("second snapshot should be degraded")
	}
	if second.Previous == nil || second.Previous.Total != 1 {
		t.Fatalf("previous backlog not retained: %+v", second.Previous)
	}
	if second.PreviousDegrade == nil || second.PreviousDegrade.Active {
		t.Fatalf("previous degrade marker not retained: %+v", second.PreviousDegrade)
	}
	if second.Degrade.Prev == nil || second.Degrade.Prev.Active {
		t.Fatalf("degrade.Prev should hold old value: %+v", second.Degrade.Prev)
	}

	if len(rec.History()) != 2 {
		t.Fatalf("history len = %d, want 2", len(rec.History()))
	}
}

func TestEvaluateReasons(t *testing.T) {
	rec := NewRecorder("unused.json", Thresholds{MaxBacklog: 5, MaxWait: 10 * time.Second})
	at := time.Now()
	if d := rec.Evaluate(backlog(6, time.Second, at)); !d.Active || d.Reason != "backlog_over_threshold" {
		t.Fatalf("backlog threshold: %+v", d)
	}
	if d := rec.Evaluate(backlog(1, 11*time.Second, at)); !d.Active || d.Reason != "wait_over_threshold" {
		t.Fatalf("wait threshold: %+v", d)
	}
	if d := rec.Evaluate(backlog(1, time.Second, at)); d.Active {
		t.Fatalf("should be healthy: %+v", d)
	}
}
