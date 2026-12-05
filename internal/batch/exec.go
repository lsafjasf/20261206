package batch

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync"
)

// run dispatches items through a worker pool. Items still pending when the
// batch is canceled are marked canceled; in-flight calls run to completion.
func (o *Orchestrator) run(st *runState, items []Item) {
	defer func() {
		o.mu.Lock()
		delete(o.runs, st.cp.BatchID)
		o.mu.Unlock()
		st.mu.Lock()
		_ = o.Store.SaveCheckpoint(st.cp)
		st.mu.Unlock()
		close(st.done)
	}()

	jobs := make(chan Item)
	var wg sync.WaitGroup
	workers := o.Workers
	if workers < 1 {
		workers = 1
	}
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for it := range jobs {
				st.mu.Lock()
				if st.canceled {
					// Cancel only stops calls that have not started yet.
					res := st.cp.Results[it.Key]
					if res.Status == StatusPending {
						res.Status = StatusCanceled
						res.Detail = "canceled before start"
						_ = o.Store.SaveCheckpoint(st.cp)
					}
					st.mu.Unlock()
					continue
				}
				st.mu.Unlock()
				o.execute(st, it)
			}
		}()
	}

	for _, it := range items {
		jobs <- it
	}
	close(jobs)
	wg.Wait()
}

// execute performs one tool call and classifies the outcome by idempotency key.
func (o *Orchestrator) execute(st *runState, it Item) {
	cp := st.cp
	res := cp.Results[it.Key]
	st.mu.Lock()
	res.Status = StatusRunning
	res.Attempts++
	_ = o.Store.SaveCheckpoint(cp)
	st.mu.Unlock()

	body, _ := json.Marshal(map[string]any{"key": it.Key, "tool": it.Tool, "args": it.Args})
	ctx, cancel := context.WithTimeout(context.Background(), o.CallTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, o.ToolURL+"/invoke", bytes.NewReader(body))
	if err != nil {
		st.mu.Lock()
		res.Status = StatusRejected
		res.Detail = err.Error()
		st.mu.Unlock()
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Caller-Id", cp.CallerID)
	req.Header.Set("X-Run-Id", cp.RunID)

	resp, err := o.Client.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			// Timed out client-side: the call may have landed. Reconcile first.
			st.mu.Lock()
			res.Status = StatusUnknown
			res.Detail = "client timeout, reconciling"
			_ = o.Store.SaveCheckpoint(cp)
			st.mu.Unlock()
			o.reconcile(st, res)
			return
		}
		st.mu.Lock()
		res.Status = StatusTimeout
		res.Detail = err.Error()
		_ = o.Store.SaveCheckpoint(cp)
		st.mu.Unlock()
		return
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))

	st.mu.Lock()
	defer st.mu.Unlock()
	if resp.StatusCode == http.StatusOK {
		res.Status = StatusSuccess
		res.Evidence = json.RawMessage(raw)
		_ = o.Store.SaveEvidence(cp.BatchID, it.Key, raw)
	} else {
		res.Status = StatusRejected
		res.ErrRaw = json.RawMessage(raw)
		res.Detail = resp.Status
		_ = o.Store.SaveError(cp.BatchID, it.Key, raw)
	}
	_ = o.Store.SaveCheckpoint(cp)
}

// reconcile settles an unknown result by asking the tool endpoint whether a
// call with this idempotency key, caller and any of this batch's run ids
// actually landed.
func (o *Orchestrator) reconcile(st *runState, res *ItemResult) {
	cp := st.cp
	req, err := http.NewRequest(http.MethodGet,
		fmt.Sprintf("%s/records?key=%s", o.ToolURL, res.Key), nil)
	if err != nil {
		return
	}
	resp, err := o.Client.Do(req)
	if err != nil {
		st.mu.Lock()
		res.Detail = "reconcile failed: " + err.Error()
		st.mu.Unlock()
		return
	}
	defer resp.Body.Close()
	var out struct {
		Records []struct {
			Key      string `json:"key"`
			CallerID string `json:"caller_id"`
			RunID    string `json:"run_id"`
		} `json:"records"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		st.mu.Lock()
		res.Detail = "reconcile decode failed: " + err.Error()
		st.mu.Unlock()
		return
	}
	for _, rec := range out.Records {
		if rec.CallerID != cp.CallerID {
			continue
		}
		for _, runID := range cp.RunIDs {
			if rec.RunID == runID {
				st.mu.Lock()
				res.Status = StatusSuccess
				res.Detail = "recovered by reconciliation"
				evidence, _ := json.Marshal(rec)
				res.Evidence = evidence
				_ = o.Store.SaveEvidence(cp.BatchID, res.Key, evidence)
				_ = o.Store.SaveCheckpoint(cp)
				st.mu.Unlock()
				return
			}
		}
	}
	st.mu.Lock()
	res.Status = StatusTimeout
	res.Detail = "reconciled: call never landed"
	_ = o.Store.SaveCheckpoint(cp)
	st.mu.Unlock()
}
