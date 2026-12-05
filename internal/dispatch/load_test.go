package dispatch

import (
	"path/filepath"
	"testing"
	"time"
)

func TestBundledMockSeedIsValid(t *testing.T) {
	seed, err := LoadSeed(filepath.Join("..", "..", "mock"))
	if err != nil {
		t.Fatalf("load mock seed: %v", err)
	}
	if len(seed.Reviewers) != 4 || len(seed.Tasks) != 5 || len(seed.Workloads) != 4 {
		t.Fatalf("unexpected mock sizes: %+v", seed)
	}
	archive, err := OpenArchive(filepath.Join(t.TempDir(), "archive.json"))
	if err != nil {
		t.Fatalf("open archive: %v", err)
	}
	service, err := NewService(seed, archive)
	if err != nil {
		t.Fatalf("new service from mock: %v", err)
	}
	service.now = func() time.Time { return fixedNow }
	decision, err := service.Decision("t-1001")
	if err != nil {
		t.Fatalf("decision from mock: %v", err)
	}
	if decision.RecommendedReviewerID == "" || len(decision.Candidates) != len(seed.Reviewers) {
		t.Fatalf("mock decision = %+v", decision)
	}
}
