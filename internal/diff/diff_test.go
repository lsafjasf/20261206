package diff_test

import (
	"reflect"
	"testing"

	"reviewgate/internal/diff"
	"reviewgate/internal/model"
	"reviewgate/internal/seed"
)

func TestCompareDemoSectionsAndAffectedSamples(t *testing.T) {
	data := seed.Demo()
	base := data.Versions[0]
	candidate := data.Versions[1]
	got, err := diff.Compare(base, candidate, data.Rubric, data.Samples)
	if err != nil {
		t.Fatal(err)
	}

	wantAnchors := []string{
		"example:ambiguous-ticket",
		"example:privacy-redaction",
		"example:refund-denial",
		"instruction:ambiguity",
		"instruction:evidence-policy",
		"output:$.properties.confidence",
		"output:$.properties.severity.description",
		"output:$.required[3]",
	}
	if !reflect.DeepEqual(got.Diff.Anchors, wantAnchors) {
		t.Fatalf("anchors = %v", got.Diff.Anchors)
	}
	if !got.Diff.RubricUnchanged {
		t.Fatal("rubric should be unchanged")
	}
	if !got.Diff.HasDifferences || !got.HasDifferences {
		t.Fatal("expected differences")
	}
	if len(got.Diff.Instructions.Modified) != 2 {
		t.Fatalf("modified instructions = %d", len(got.Diff.Instructions.Modified))
	}
	if len(got.Diff.Examples.Added) != 1 || len(got.Diff.Examples.Modified) != 2 {
		t.Fatalf("examples added=%d modified=%d", len(got.Diff.Examples.Added), len(got.Diff.Examples.Modified))
	}
	wantSchemaPaths := []string{
		"$.properties.confidence",
		"$.properties.severity.description",
		"$.required[3]",
	}
	if len(got.Diff.OutputSchema) != len(wantSchemaPaths) {
		t.Fatalf("schema changes = %+v", got.Diff.OutputSchema)
	}
	for i, path := range wantSchemaPaths {
		if got.Diff.OutputSchema[i].Path != path {
			t.Fatalf("schema path[%d] = %s, want %s", i, got.Diff.OutputSchema[i].Path, path)
		}
	}

	wantAffected := []string{"smp-ambiguous", "smp-refund-basic", "smp-clear-answer", "smp-escalation"}
	gotAffected := make([]string, 0, len(got.AffectedSamples))
	for _, sample := range got.AffectedSamples {
		gotAffected = append(gotAffected, sample.SampleID)
	}
	if !reflect.DeepEqual(gotAffected, wantAffected) {
		t.Fatalf("affected = %v", gotAffected)
	}
	if !reflect.DeepEqual(got.UnaffectedSampleIDs, []string{"smp-control"}) {
		t.Fatalf("unaffected = %v", got.UnaffectedSampleIDs)
	}
}

func TestCompareCatchesRubricIdentityChange(t *testing.T) {
	data := seed.Demo()
	candidate := data.Versions[1]
	candidate.RubricID = "other-rubric"
	got, err := diff.Compare(data.Versions[0], candidate, data.Rubric, data.Samples)
	if err != nil {
		t.Fatal(err)
	}
	if got.Diff.RubricUnchanged {
		t.Fatal("rubric identity change must be visible")
	}
}

func TestCompareInstructionAddRemove(t *testing.T) {
	data := seed.Demo()
	base := data.Versions[0]
	candidate := base
	candidate.ID = "candidate-add-remove"
	candidate.Status = model.StatusShadow
	candidate.Instructions = []model.Instruction{
		{ID: "scope", Text: base.Instructions[0].Text},
		{ID: "new-rule", Text: "Prefer explicit citations."},
	}
	got, err := diff.Compare(base, candidate, data.Rubric, data.Samples)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Diff.Instructions.Added) != 1 || got.Diff.Instructions.Added[0].ID != "new-rule" {
		t.Fatalf("added = %+v", got.Diff.Instructions.Added)
	}
	if len(got.Diff.Instructions.Removed) != 4 {
		t.Fatalf("removed = %+v", got.Diff.Instructions.Removed)
	}
}
