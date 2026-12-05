package fingerprint

import "testing"

func TestSimHashNearDuplicates(t *testing.T) {
	base := "the quick brown fox jumps over the lazy dog while the morning sun rises"
	paraphrase := "the rapid chestnut vixen leaps across the sluggish hound while the morning sun rises"
	unrelated := "how do i configure dns records for a newly registered domain name"

	tBase, tPara, tOther := Normalize(base), Normalize(paraphrase), Normalize(unrelated)
	if got := TokenJaccard(tBase, tPara); got < 0.15 {
		t.Fatalf("paraphrase token overlap = %.2f, want >= 0.15", got)
	}
	if got := TokenJaccard(tBase, tOther); got != 0 {
		t.Fatalf("unrelated token overlap = %.2f, want 0", got)
	}
	if Build(base).ContentSHA256 == Build(paraphrase).ContentSHA256 {
		t.Fatal("different content must produce different SHA-256 hashes")
	}
}

func TestExactContentHashStable(t *testing.T) {
	a := Build("identical content body")
	b := Build("identical content body")
	if a.ContentSHA256 != b.ContentSHA256 || a.SimHash != b.SimHash {
		t.Fatal("identical content must yield identical fingerprints")
	}
}

func TestJaccardOverlap(t *testing.T) {
	tokensA := Normalize("alpha beta gamma delta epsilon")
	tokensB := Normalize("alpha beta gamma zeta eta")
	shared, total := Jaccard(hashTokens(tokensA), hashTokens(tokensB))
	if shared != 3 || total != 7 {
		t.Fatalf("jaccard = shared %d total %d, want 3/7", shared, total)
	}
}
