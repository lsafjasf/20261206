package diff

import "testing"

func TestCompareIdentical(t *testing.T) {
	d := Compare("same text", "same text")
	if d.DeletedRunes != 0 || d.InsertedRunes != 0 || d.CommonRunes != 9 || len(d.Hunks) != 0 {
		t.Fatalf("identical text should have no hunks, got %+v", d)
	}
	if d.ChangeRatio() != 0 {
		t.Fatalf("identical change ratio = %v, want 0", d.ChangeRatio())
	}
}

func TestCompareRewritten(t *testing.T) {
	d := Compare("the quick fox", "the rapid fox")
	if len(d.Hunks) == 0 {
		t.Fatal("expected at least one diff hunk")
	}
	if d.CommonRunes == 0 {
		t.Fatal("rewritten text still shares common runes")
	}
	if d.ChangeRatio() <= 0 || d.ChangeRatio() > 1 {
		t.Fatalf("change ratio out of range: %v", d.ChangeRatio())
	}
}

func TestCompareEmpty(t *testing.T) {
	d := Compare("", "")
	if d.ChangeRatio() != 0 {
		t.Fatal("empty pair should report zero change")
	}
}
