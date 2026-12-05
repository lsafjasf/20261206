package batch

import (
	"testing"
	"time"
)

func TestRetryOnlyFailedItems(t *testing.T) {
	o, m, _ := newHarness(t)
	_, err := o.Submit(Request{
		BatchID: "b2", CallerID: "caller-2", RunID: "run-2",
		Items: []Item{
			{Key: "ok-a", Tool: "search"},
			{Key: "reject-b", Tool: "search"},
			{Key: "flake-c", Tool: "search"},
		},
	})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	cp := waitCheckpoint(t, o, "b2")
	if cp.Results["flake-c"].Status != StatusRejected {
		t.Fatalf("flake-c first attempt = %s, want rejected", cp.Results["flake-c"].Status)
	}

	if _, err = o.Retry("b2"); err != nil {
		t.Fatalf("retry: %v", err)
	}
	cp = waitCheckpoint(t, o, "b2")

	if cp.Version != 2 || len(cp.RunIDs) != 2 {
		t.Errorf("version=%d run_ids=%v", cp.Version, cp.RunIDs)
	}
	if got := cp.Results["flake-c"].Status; got != StatusSuccess {
		t.Errorf("flake-c after retry = %s", got)
	}
	if got := cp.Results["reject-b"].Status; got != StatusRejected {
		t.Errorf("reject-b after retry = %s", got)
	}
	if cp.Results["ok-a"].Attempts != 1 {
		t.Errorf("ok-a attempts = %d, want 1", cp.Results["ok-a"].Attempts)
	}
	if n := len(m.Records("ok-a")); n != 1 {
		t.Errorf("ok-a mock records = %d, want 1 (no duplicate success)", n)
	}
	seen := map[string]bool{}
	for _, rec := range m.Records("flake-c") {
		seen[rec.RunID] = true
	}
	if !seen["run-2"] || !seen["run-2/v2"] {
		t.Errorf("flake-c record run ids = %v", seen)
	}
}

func TestCancelStopsOnlyPending(t *testing.T) {
	o, _, _ := newHarness(t)
	o.Workers = 2
	items := []Item{
		{Key: "slow-1", Tool: "search"},
		{Key: "slow-2", Tool: "search"},
		{Key: "slow-3", Tool: "search"},
		{Key: "slow-4", Tool: "search"},
		{Key: "slow-5", Tool: "search"},
	}
	if _, err := o.Submit(Request{BatchID: "b3", CallerID: "c3", RunID: "r3", Items: items}); err != nil {
		t.Fatalf("submit: %v", err)
	}
	time.Sleep(50 * time.Millisecond)
	if err := o.Cancel("b3"); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	cp := waitCheckpoint(t, o, "b3")

	if !cp.Canceled {
		t.Error("checkpoint not marked canceled")
	}
	var canceled, finished int
	for _, r := range cp.Results {
		switch r.Status {
		case StatusCanceled:
			canceled++
			if r.Attempts != 0 {
				t.Errorf("%s canceled after %d attempts", r.Key, r.Attempts)
			}
		case StatusSuccess:
			finished++
		default:
			t.Errorf("%s unexpected status %s", r.Key, r.Status)
		}
	}
	if canceled != 3 || finished != 2 {
		t.Errorf("canceled=%d finished=%d, want 3/2", canceled, finished)
	}

	if _, err := o.Retry("b3"); err != nil {
		t.Fatalf("retry after cancel: %v", err)
	}
	cp = waitCheckpoint(t, o, "b3")
	for _, r := range cp.Results {
		if r.Status != StatusSuccess {
			t.Errorf("%s = %s after retry, want success", r.Key, r.Status)
		}
	}
}

func TestTimeoutNeverLanded(t *testing.T) {
	o, _, _ := newHarness(t)
	o.ToolURL = "http://127.0.0.1:1"
	if _, err := o.Submit(Request{
		BatchID: "b4", CallerID: "c4", RunID: "r4",
		Items: []Item{{Key: "ok-x", Tool: "search"}},
	}); err != nil {
		t.Fatalf("submit: %v", err)
	}
	cp := waitCheckpoint(t, o, "b4")
	if got := cp.Results["ok-x"].Status; got != StatusTimeout {
		t.Errorf("status = %s, want timeout", got)
	}
}
