package recall

import (
	"testing"

	"termsvc/internal/domain"
)

func TestContainsSurface(t *testing.T) {
	cases := []struct {
		text, surface string
		want          bool
	}{
		{"贷款风险定价", "贷款", true},
		{"DK exposure rose", "DK", true},
		{"DKX exposure rose", "DK", false},
		{"mortgage loan book", "loan", true},
		{"unrelated text", "贷款", false},
	}
	for _, c := range cases {
		if got := ContainsSurface(c.text, c.surface); got != c.want {
			t.Errorf("ContainsSurface(%q,%q)=%v want %v", c.text, c.surface, got, c.want)
		}
	}
}

func TestExpandTagsAndContamination(t *testing.T) {
	state := &domain.MappingState{
		LanguagePair: "zh-en",
		Domain:       "finance",
		Version:      3,
		Terms: []domain.Term{
			{
				ID: "t-1", Source: "贷款", Abbreviations: []string{"DK"},
				Preferred: "loan", Status: domain.StatusLocked,
			},
			{
				ID: "t-2", Source: "信贷", Abbreviations: []string{"DK"},
				Preferred: "credit", Status: domain.StatusLocked,
			},
		},
		Conflicts: []domain.Conflict{
			{ID: "cf-1", Kind: "abbreviation-collision", Surface: "dk", Resolved: false},
		},
	}
	engine := NewEngine(nil)
	res := engine.Expand(state, "DK 与贷款组合扩张", "")
	if !res.Contaminated {
		t.Fatal("expected contamination from unresolved abbreviation conflict")
	}
	if len(res.Tags) != 3 {
		t.Fatalf("got %d tags, want 3: %+v", len(res.Tags), res.Tags)
	}
	for _, tag := range res.Tags {
		if tag.Version != 3 {
			t.Errorf("tag version=%d want 3", tag.Version)
		}
	}

	clean := engine.Expand(state, "贷款规模", "")
	if clean.Contaminated {
		t.Fatal("plain 贷款 hit must not be contaminated")
	}
}

func TestRetagStampsPreviousVersion(t *testing.T) {
	state := &domain.MappingState{
		LanguagePair: "zh-en", Domain: "finance", Version: 5,
		Terms: []domain.Term{{
			ID: "t-1", Source: "贷款", Preferred: "loan", Status: domain.StatusLocked,
		}},
	}
	engine := NewEngine(nil)
	q := &domain.RegisteredQuery{
		ID: "q-1", LanguagePair: "zh-en", Domain: "finance",
		Text: "贷款", LastRun: &domain.RunRecord{Version: 9},
	}
	res := engine.Retag(state, q)
	if len(res.Tags) != 1 || res.Tags[0].RetaggedFrom != 9 {
		t.Fatalf("retag marker missing: %+v", res.Tags)
	}
	if res.Tags[0].RetaggedAt == nil {
		t.Fatal("retaggedAt should be set")
	}
}
