package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestDedupBy(t *testing.T) {
	items := []string{"a", "b", "a", "c", "b"}
	unique, dropped := dedupBy(items, func(s string) string { return s })
	if dropped != 2 || len(unique) != 3 {
		t.Fatalf("dropped=%d unique=%v", dropped, unique)
	}
}

func TestLeaseConflict(t *testing.T) {
	lm := NewLeaseManager(time.Now)
	first, err := lm.Acquire("res", "holder-1", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := lm.Acquire("res", "holder-2", time.Minute); err == nil {
		t.Fatal("expected conflict for active lease")
	}
	lm.Release(first.ID)
	if _, err := lm.Acquire("res", "holder-2", time.Minute); err != nil {
		t.Fatalf("expected acquire after release: %v", err)
	}
}

func TestReconcileFlipAndTieMismatch(t *testing.T) {
	p := Pair{ID: "p1", A: Answer{ID: "a"}, B: Answer{ID: "b"}}
	flip := reconcile(p,
		Evaluation{WinnerID: "a", Scores: map[string]float64{"a": 8, "b": 6}},
		Evaluation{WinnerID: "b", Scores: map[string]float64{"a": 6, "b": 8}})
	if flip.Status != "inconsistent" || flip.ReviewCodes[0] != "order_verdict_flip" {
		t.Fatalf("flip: %+v", flip)
	}
	if flip.AveragePreferredAnswerID != "" {
		t.Fatalf("flip average should be empty: %+v", flip)
	}
	tm := reconcile(p,
		Evaluation{WinnerID: "a", Scores: map[string]float64{"a": 9, "b": 7}},
		Evaluation{WinnerID: "", Scores: map[string]float64{"a": 8, "b": 8}})
	if tm.Status != "inconsistent" || tm.ReviewCodes[0] != "verdict_tie_mismatch" {
		t.Fatalf("tie mismatch: %+v", tm)
	}
	if tm.AveragePreferredAnswerID != "a" || tm.StableAnswerID != "" {
		t.Fatalf("mean trap fields: %+v", tm)
	}
	stable := reconcile(p,
		Evaluation{WinnerID: "a", Scores: map[string]float64{"a": 9, "b": 4}},
		Evaluation{WinnerID: "a", Scores: map[string]float64{"a": 9, "b": 4}})
	if stable.Status != "consistent" || stable.StableAnswerID != "a" || stable.ReviewRequired {
		t.Fatalf("stable: %+v", stable)
	}
}

func TestBlindQueryHidesIdentity(t *testing.T) {
	pairs := seedPairs()
	sources := seedSources()
	for _, p := range pairs {
		blob, _ := json.Marshal(BlindQuery(p, sources))
		for _, idn := range seedIdentities() {
			if strings.Contains(string(blob), idn.ModelID) || strings.Contains(string(blob), idn.Name) {
				t.Fatalf("identity leaked for %s in pair %s", idn.ModelID, p.ID)
			}
		}
	}
}

func TestPipelineEndToEnd(t *testing.T) {
	dir := t.TempDir()
	store := NewStore(dir)
	res, err := runPipeline(store)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Reasons) != 8 || len(res.Consistency) != 4 {
		t.Fatalf("reasons=%d consistency=%d", len(res.Reasons), len(res.Consistency))
	}
	if !res.Probe.ConflictRejected {
		t.Fatal("lease conflict probe was not rejected")
	}
	check := runChecks(store)
	if !check.OK {
		t.Fatalf("checks failed: %v", check.Failures)
	}
	mandatory, advisory := 0, 0
	for _, rv := range res.Reviews {
		if rv.Kind == "mandatory" {
			mandatory++
		} else {
			advisory++
		}
	}
	if mandatory != 2 || advisory != 1 {
		t.Fatalf("mandatory=%d advisory=%d", mandatory, advisory)
	}
}
