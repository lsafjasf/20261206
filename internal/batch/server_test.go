package batch

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

// The mock records arrivals with caller/run ids; delayed keys complete
// out of order relative to submission order.
func TestMockOutOfOrderAndDelayed(t *testing.T) {
	o, m, _ := newHarness(t)
	o.Workers = 4
	items := []Item{
		{Key: "slow-late", Tool: "search"},
		{Key: "ok-early", Tool: "search"},
	}
	if _, err := o.Submit(Request{BatchID: "b5", CallerID: "c5", RunID: "r5", Items: items}); err != nil {
		t.Fatalf("submit: %v", err)
	}
	cp := waitCheckpoint(t, o, "b5")
	for _, r := range cp.Results {
		if r.Status != StatusSuccess {
			t.Errorf("%s = %s, want success", r.Key, r.Status)
		}
	}
	recs := m.Records("")
	if len(recs) != 2 {
		t.Fatalf("records = %d, want 2", len(recs))
	}
	for _, rec := range recs {
		if rec.CallerID != "c5" || rec.RunID != "r5" {
			t.Errorf("record caller/run = %s/%s, want c5/r5", rec.CallerID, rec.RunID)
		}
	}
	if cp.Results["slow-late"].Detail != "recovered by reconciliation" {
		t.Errorf("slow-late detail = %q", cp.Results["slow-late"].Detail)
	}
}

func TestAcceptanceHandlerEndToEnd(t *testing.T) {
	o, _, _ := newHarness(t)
	srv := httptest.NewServer(Handler(o))
	defer srv.Close()

	body := `{"batch_id":"b6","caller_id":"c6","run_id":"r6","items":[` +
		`{"key":"ok-1","tool":"search"},{"key":"flake-1","tool":"search"}]}`
	resp, err := http.Post(srv.URL+"/batches", "application/json", bytes.NewBufferString(body))
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("submit status = %d", resp.StatusCode)
	}
	resp, err = http.Post(srv.URL+"/batches", "application/json", bytes.NewBufferString(body))
	if err != nil {
		t.Fatalf("resubmit: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("resubmit status = %d, want 409", resp.StatusCode)
	}

	o.Wait("b6")
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/batches/b6/retry", nil)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("retry: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("retry status = %d", resp.StatusCode)
	}
	o.Wait("b6")

	resp, err = http.Get(srv.URL + "/batches/b6")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	defer resp.Body.Close()
	var cp Checkpoint
	if err := json.NewDecoder(resp.Body).Decode(&cp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if cp.Version != 2 {
		t.Errorf("version = %d, want 2", cp.Version)
	}
	for key, r := range cp.Results {
		if r.Status != StatusSuccess {
			t.Errorf("%s = %s, want success", key, r.Status)
		}
	}
}

func TestConcurrentBatches(t *testing.T) {
	o, _, _ := newHarness(t)
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func(id string) {
			defer wg.Done()
			if _, err := o.Submit(Request{
				BatchID: id, CallerID: "c", RunID: "r-" + id,
				Items: []Item{{Key: "ok-1", Tool: "t"}, {Key: "slow-1", Tool: "t"}},
			}); err != nil {
				t.Errorf("submit %s: %v", id, err)
			}
		}(string(rune('a' + i)))
	}
	wg.Wait()
	for _, id := range []string{"a", "b", "c", "d"} {
		o.Wait(id)
		cp, err := o.Checkpoint(id)
		if err != nil {
			t.Fatalf("checkpoint %s: %v", id, err)
		}
		for key, r := range cp.Results {
			if r.Status != StatusSuccess {
				t.Errorf("%s/%s = %s", id, key, r.Status)
			}
		}
	}
}
