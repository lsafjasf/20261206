package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

const mockFixture = `{
  "sources": [],
  "retractions": [],
  "claims": [{"id": "CL", "text": "t", "sentenceIds": ["S1"]}],
  "sentences": [{"id": "S1", "text": "s"}],
  "evidence": [],
  "archivedConclusions": []
}`

func newTestStore(t *testing.T) *Store {
	t.Helper()
	root := t.TempDir()
	dataDir := filepath.Join(root, "data")
	outDir := filepath.Join(root, "out")
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "mock.json"), []byte(mockFixture), 0o644); err != nil {
		t.Fatal(err)
	}
	st, err := New(dataDir, outDir)
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	return st
}

func TestAdjudicationArchivesPriorVerdictButKeepsRecord(t *testing.T) {
	st := newTestStore(t)
	first, err := st.AddAdjudication(Adjudication{
		ClaimID: "CL", SentenceID: "S1", Verdict: "support", Reviewer: "r1",
	})
	if err != nil {
		t.Fatal(err)
	}
	second, err := st.AddAdjudication(Adjudication{
		ClaimID: "CL", SentenceID: "S1", Verdict: "refute", Reviewer: "r2",
		RetainedConflict: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	all := st.Adjudications()
	if len(all) != 2 {
		t.Fatalf("both adjudications must be retained, got %d", len(all))
	}
	if all[0].ID != first.ID || all[0].Status != "archived" || all[0].ArchivedAt.IsZero() {
		t.Fatalf("prior verdict must be archived, got %+v", all[0])
	}
	if all[1].ID != second.ID || all[1].Status != "active" {
		t.Fatalf("new verdict must be active, got %+v", all[1])
	}
	raw, err := os.ReadFile(st.adjudicationPath)
	if err != nil {
		t.Fatal(err)
	}
	var persisted adjudicationFile
	if err := json.Unmarshal(raw, &persisted); err != nil {
		t.Fatal(err)
	}
	if len(persisted.Adjudications) != 2 {
		t.Fatalf("JSON file must retain both records, got %d", len(persisted.Adjudications))
	}
}

func TestCandidateNeverBecomesAdjudication(t *testing.T) {
	st := newTestStore(t)
	cand, err := st.AddCandidate(ModelCandidate{
		ClaimID: "CL", SentenceID: "S1", Model: "m1", Suggested: "refute",
	})
	if err != nil {
		t.Fatal(err)
	}
	if cand.Status != "candidate" || cand.Kind != "model_candidate" {
		t.Fatalf("candidate must stay labeled as candidate: %+v", cand)
	}
	if len(st.Adjudications()) != 0 {
		t.Fatal("model candidate must not create an adjudication")
	}
	if len(st.Candidates()) != 1 {
		t.Fatal("candidate must be persisted in its own file")
	}
}

func TestValidationRejectsEmptyVerdict(t *testing.T) {
	st := newTestStore(t)
	if _, err := st.AddAdjudication(Adjudication{SentenceID: "S1"}); err == nil {
		t.Fatal("expected validation error for empty verdict")
	}
}
