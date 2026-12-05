package dictionary

import (
	"testing"

	"termsvc/internal/domain"
	"termsvc/internal/recall"
	"termsvc/internal/regional"
	"termsvc/internal/store"
)

const (
	pair = "zh-en"
	dom  = "finance"
)

func newTestService(t *testing.T) (*Service, *store.Store, *recall.Registry) {
	t.Helper()
	dir := t.TempDir()
	if err := regional.EnsureLoaded(dir, []regional.Entry{{
		LanguagePair: pair, Domain: dom, Surface: "贷款",
		Variants: []regional.Variant{{Region: "hk", Translation: "facility"}},
	}}); err != nil {
		t.Fatal(err)
	}
	prov, err := regional.LoadProvider(dir)
	if err != nil {
		t.Fatal(err)
	}
	st := store.New(dir)
	engine := recall.NewEngine(prov)
	reg := recall.NewRegistry(st, engine)
	return NewService(st, reg), st, reg
}

func candidates(primary string, conf float64) []domain.Candidate {
	return []domain.Candidate{{Translation: primary, Confidence: conf, Source: "test"}}
}

func TestLowConfidenceIsQuarantinedNotMerged(t *testing.T) {
	svc, _, _ := newTestService(t)
	if _, err := svc.InitMapping(pair, dom); err != nil {
		t.Fatal(err)
	}
	res, err := svc.Submit(SubmitRequest{
		LanguagePair: pair, Domain: dom, Source: "按揭",
		Confidence: 0.4, Actor: "bot", Candidates: candidates("mortgage", 0.4),
	})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Quarantined {
		t.Fatal("low-confidence submission must be quarantined")
	}
	state, _ := svc.GetMapping(pair, dom)
	if len(state.Terms) != 0 || len(state.Quarantined) != 1 {
		t.Fatalf("quarantine rules violated: %+v", state)
	}

	// Locking a quarantined term directly must fail.
	_, err = svc.Approve(ApprovalRequest{
		LanguagePair: pair, Domain: dom, TermID: res.Term.ID,
		Action: domain.ActionLock, Actor: "reviewer",
	})
	if err == nil {
		t.Fatal("expected lock on quarantined term to fail")
	}

	// Promote via audited approval, then lock.
	promoted, err := svc.Approve(ApprovalRequest{
		LanguagePair: pair, Domain: dom, TermID: res.Term.ID,
		Action: domain.ActionPromote, Actor: "reviewer", NewConfidence: 0.8,
	})
	if err != nil {
		t.Fatal(err)
	}
	if promoted.Term.Status != domain.StatusPending {
		t.Fatalf("status=%s want pending", promoted.Term.Status)
	}
	locked, err := svc.Approve(ApprovalRequest{
		LanguagePair: pair, Domain: dom, TermID: res.Term.ID,
		Action: domain.ActionLock, Actor: "reviewer",
		PreferredTranslation: "mortgage",
	})
	if err != nil {
		t.Fatal(err)
	}
	if locked.Term.Status != domain.StatusLocked || locked.Term.Preferred != "mortgage" {
		t.Fatalf("lock failed: %+v", locked.Term)
	}
}

func TestConflictAffectedParagraphsAndArchive(t *testing.T) {
	svc, st, reg := newTestService(t)
	if _, err := svc.InitMapping(pair, dom); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveParagraphs([]domain.Paragraph{
		{ID: "p-1", LanguagePair: pair, Domain: dom, Text: "贷款与DK敞口"},
	}); err != nil {
		t.Fatal(err)
	}

	first, err := svc.Submit(SubmitRequest{
		LanguagePair: pair, Domain: dom, Source: "贷款",
		Abbreviations: []string{"DK"}, Confidence: 0.9, Actor: "a",
		Candidates: candidates("loan", 0.9),
	})
	if err != nil {
		t.Fatal(err)
	}
	second, err := svc.Submit(SubmitRequest{
		LanguagePair: pair, Domain: dom, Source: "信贷",
		Abbreviations: []string{"DK"}, Confidence: 0.9, Actor: "a",
		Candidates: candidates("credit", 0.9),
	})
	if err != nil {
		t.Fatal(err)
	}

	for _, id := range []string{first.Term.ID, second.Term.ID} {
		if _, err := svc.Approve(ApprovalRequest{
			LanguagePair: pair, Domain: dom, TermID: id,
			Action: domain.ActionLock, Actor: "reviewer",
		}); err != nil {
			t.Fatal(err)
		}
	}

	state, _ := svc.GetMapping(pair, dom)
	found := false
	for _, c := range state.Conflicts {
		if c.Kind == ConflictAbbreviation && c.Surface == "dk" {
			found = true
		}
	}
	if !found {
		t.Fatalf("abbreviation collision not detected: %+v", state.Conflicts)
	}

	versions, err := svc.Versions(pair, dom)
	if err != nil || len(versions) != 3 || versions[0] != 0 {
		t.Fatalf("versions=%v err=%v", versions, err)
	}
	archive, err := svc.Archive(pair, dom, versions[2])
	if err != nil {
		t.Fatal(err)
	}
	if len(archive.AffectedParagraphs) != 1 || archive.AffectedParagraphs[0] != "p-1" {
		t.Fatalf("affected paragraphs wrong: %v", archive.AffectedParagraphs)
	}
	if archive.RollbackPoint == nil || archive.RollbackPoint.Version != versions[1] {
		t.Fatalf("rollback point wrong: %+v", archive.RollbackPoint)
	}
	if archive.RollbackPoint.ArchiveFile == "" {
		t.Fatal("rollback point must reference an archive file")
	}

	// Only the related registered query is re-run after a term change.
	if _, err := reg.Register(state, "无关查询 equity", ""); err != nil {
		t.Fatal(err)
	}
	related, err := reg.Register(state, "贷款投放加快", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Approve(ApprovalRequest{
		LanguagePair: pair, Domain: dom, TermID: first.Term.ID,
		Action: domain.ActionReject, Actor: "reviewer",
	}); err != nil {
		t.Fatal(err)
	}
	got, err := reg.Get(related.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.RunCount != 2 {
		t.Fatalf("related query rerun count=%d want 2", got.RunCount)
	}
	other, _ := reg.Get("q-1")
	if other.RunCount != 1 {
		t.Fatalf("unrelated query must not rerun: %d", other.RunCount)
	}
}

func TestRollbackRetagsRecall(t *testing.T) {
	svc, st, reg := newTestService(t)
	if _, err := svc.InitMapping(pair, dom); err != nil {
		t.Fatal(err)
	}
	res, err := svc.Submit(SubmitRequest{
		LanguagePair: pair, Domain: dom, Source: "贷款",
		Confidence: 0.9, Actor: "a", Candidates: candidates("loan", 0.9),
	})
	if err != nil {
		t.Fatal(err)
	}
	locked, err := svc.Approve(ApprovalRequest{
		LanguagePair: pair, Domain: dom, TermID: res.Term.ID,
		Action: domain.ActionLock, Actor: "reviewer",
	})
	if err != nil {
		t.Fatal(err)
	}
	state, _ := svc.GetMapping(pair, dom)
	q, err := reg.Register(state, "贷款余额", "")
	if err != nil {
		t.Fatal(err)
	}

	rollbackTarget := locked.Archive.Version
	archive, err := svc.Rollback(pair, dom, rollbackTarget, "reviewer", "undo")
	if err != nil {
		t.Fatal(err)
	}
	if archive.Trigger != domain.TriggerRollback || archive.RollbackPoint == nil {
		t.Fatalf("rollback archive wrong: %+v", archive)
	}
	if archive.RollbackPoint.Version != rollbackTarget {
		t.Fatalf("rollback point=%d want %d", archive.RollbackPoint.Version, rollbackTarget)
	}
	wantPath := st.ArchivePath(pair, dom, rollbackTarget)
	if archive.RollbackPoint.ArchiveFile != wantPath {
		t.Fatalf("archive file=%q want %q", archive.RollbackPoint.ArchiveFile, wantPath)
	}
	restored, _ := svc.GetMapping(pair, dom)
	for _, term := range restored.Terms {
		if term.ID == res.Term.ID && term.Status != domain.StatusLocked {
			t.Fatalf("restored term lost locked status: %+v", term)
		}
	}
	got, _ := reg.Get(q.ID)
	if got.LastRun.Reason != "rollback-retag" {
		t.Fatalf("retag reason=%s", got.LastRun.Reason)
	}
	if len(got.LastRun.Tags) == 0 || got.LastRun.Tags[0].RetaggedFrom == 0 {
		t.Fatalf("retag marker missing: %+v", got.LastRun.Tags)
	}
}
