package recall_test

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"rewriteguard/internal/domain"
	"rewriteguard/internal/mock"
	"rewriteguard/internal/recall"
	"rewriteguard/internal/rewrite"
)

func build(t *testing.T, mockID string) (domain.QuerySnapshot, []domain.RewriteVariant, rewrite.Result) {
	t.Helper()
	now := time.Date(2026, 12, 6, 4, 0, 0, 0, time.UTC)
	q, err := mock.NewProvider().Query(mockID)
	if err != nil {
		t.Fatal(err)
	}
	original := q.Original()
	snapshot := domain.QuerySnapshot{
		ID: "snap-" + mockID, Digest: domain.ComputeSnapshotDigest(original),
		Original: original, CreatedAt: now,
	}
	variants := rewrite.NewGenerator().Generate(snapshot, q, now)
	result := rewrite.NewGuard().Validate(snapshot, variants, now)
	return snapshot, variants, result
}

func TestRecallKeepsSourcesSideBySide(t *testing.T) {
	snapshot, variants, result := build(t, "amb-scope-phone")
	if result.Status != domain.SnapshotReady {
		t.Fatalf("snapshot status = %s", result.Status)
	}
	now := time.Date(2026, 12, 6, 4, 1, 0, 0, time.UTC)
	group, err := recall.NewEngine().Run(snapshot, variants, nil, 50, now)
	if err != nil {
		t.Fatal(err)
	}
	if group.MergeMode != "per_source" || group.SourceCount != 3 {
		t.Fatalf("unexpected grouping: mode=%s sources=%d", group.MergeMode, group.SourceCount)
	}
	if len(group.Sources) != 3 {
		t.Fatalf("results_by_source len = %d", len(group.Sources))
	}
	seen := map[string]domain.SourceRecall{}
	for _, source := range group.Sources {
		seen[source.SourceID] = source
		if source.SnapshotID != snapshot.ID || source.SnapshotDigest != snapshot.Digest {
			t.Fatalf("source %s does not share snapshot", source.SourceID)
		}
		for _, item := range source.Results {
			if item.SourceID != source.SourceID {
				t.Fatalf("item %s lost source %s", item.ID, source.SourceID)
			}
			if source.SourceID == domain.SourceOriginal && item.Category != "phone" {
				t.Fatalf("original source leaked category %s", item.Category)
			}
		}
	}
	original := seen[domain.SourceOriginal]
	if len(original.Results) != 2 {
		t.Fatalf("original results = %d, want 2", len(original.Results))
	}
	wide := seen["rw-02-scope_widen"]
	if len(wide.Results) != 4 {
		t.Fatalf("widened results = %d, want 4", len(wide.Results))
	}
	raw, _ := json.Marshal(group)
	var top map[string]json.RawMessage
	if err := json.Unmarshal(raw, &top); err != nil {
		t.Fatal(err)
	}
	if _, exists := top["results"]; exists {
		t.Fatalf("response contains a merged source-less results list: %s", raw)
	}
	if _, exists := top["results_by_source"]; !exists {
		t.Fatalf("response lacks results_by_source: %s", raw)
	}
}

func TestRecallFiltersNegationPerSource(t *testing.T) {
	snapshot, variants, result := build(t, "amb-neg-nuts")
	if result.Status != domain.SnapshotStopped {
		t.Fatalf("negation prompt should stop before recall")
	}
	// Even valid variants are not executed when the pipeline is stopped.
	now := time.Date(2026, 12, 6, 4, 1, 0, 0, time.UTC)
	group, err := recall.NewEngine().Run(snapshot, variants, []string{"rw-01-synonym_expand"}, 50, now)
	if err != nil {
		t.Fatal(err)
	}
	// The recall engine itself is deterministic; the service is responsible
	// for refusing stopped snapshots. Here we verify negation filtering.
	for _, source := range group.Sources {
		for _, item := range source.Results {
			if item.ID == "p-snack-03" {
				t.Fatalf("source %s recalled nut product despite negation", source.SourceID)
			}
		}
	}
	if len(group.Sources) != 2 {
		t.Fatalf("expected original + requested rewrite, got %d", len(group.Sources))
	}
}

func TestRecallRejectsInvalidSource(t *testing.T) {
	snapshot, variants, _ := build(t, "amb-neg-laptop")
	now := time.Date(2026, 12, 6, 4, 1, 0, 0, time.UTC)
	_, err := recall.NewEngine().Run(snapshot, variants, []string{"rw-03-negation_relax"}, 50, now)
	if !errors.Is(err, recall.ErrSourceInvalid) {
		t.Fatalf("invalid source error = %v", err)
	}
	_, err = recall.NewEngine().Run(snapshot, variants, []string{"rw-99-missing"}, 50, now)
	if !errors.Is(err, recall.ErrSourceNotFound) {
		t.Fatalf("missing source error = %v", err)
	}
}
