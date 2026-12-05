package app

import (
	"strings"
	"testing"
)

func TestExtractAndValidateProtectedFragments(t *testing.T) {
	answer := "本团队保证在 30 天内为 Acme 交付 2 个 API 模块，不晚于 2026-12-20。"
	fragments := ExtractProtected(answer, []string{"Acme"})
	for _, want := range []string{"30 天", "2 个", "2026-12-20", "Acme", "保证", "不晚于", "API"} {
		if !containsText(fragments, want) {
			t.Fatalf("protected fragment %q not extracted: %#v", want, fragments)
		}
	}

	generated, err := MockGenerator{}.Generate(answer, "natural", fragments, "mock-1.2")
	if err != nil {
		t.Fatal(err)
	}
	validation := ValidateProtected(generated, fragments)
	if !validation.OK {
		t.Fatalf("valid rewrite rejected: %#v", validation)
	}

	changed := strings.Replace(generated, "30", "60", 1)
	validation = ValidateProtected(changed, fragments)
	if validation.OK {
		t.Fatalf("changed number accepted: %#v", validation)
	}
}

func TestGeneratorFrontsTimeExpression(t *testing.T) {
	answer := "我们将于 Friday 在 30 天内完成交付。"
	fragments := ExtractProtected(answer, nil)
	generated, err := MockGenerator{}.Generate(answer, "natural", fragments, "mock-1.2")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(generated, "在 30 天内，") {
		t.Fatalf("expected fronted time expression, got %q", generated)
	}
	if !ValidateProtected(generated, fragments).OK {
		t.Fatalf("generated answer changed a protected fragment: %q", generated)
	}
}

func TestValidationRejectsNewCommitment(t *testing.T) {
	fragments := ExtractProtected("The team will deliver on Friday.", nil)
	validation := ValidateProtected("The team will guarantee delivery on Friday.", fragments)
	if validation.OK {
		t.Fatalf("new commitment was accepted: %#v", validation)
	}
}

func TestVariantsProduceDistinctRewrites(t *testing.T) {
	answer := "本团队承诺在 2026-12-20 前，为 Acme 提供 2 个 API 模块。"
	fragments := ExtractProtected(answer, nil)
	formal, err := MockGenerator{}.Generate(answer, "formal", fragments, "mock-1.2")
	if err != nil {
		t.Fatal(err)
	}
	concise, err := MockGenerator{}.Generate(answer, "concise", fragments, "mock-1.2")
	if err != nil {
		t.Fatal(err)
	}
	if formal == concise {
		t.Fatalf("variants should produce distinct rewrites: %q", formal)
	}
	if !ValidateProtected(formal, fragments).OK || !ValidateProtected(concise, fragments).OK {
		t.Fatal("variant rewrite changed protected fragments")
	}
}

func TestNaturalRewriteKeepsFullDate(t *testing.T) {
	answer := "本团队承诺在 2026-12-20 前，为 Acme 交付 2 个 API 模块，并提供 30 天免费保修。"
	fragments := ExtractProtected(answer, nil)
	natural, err := MockGenerator{}.Generate(answer, "natural", fragments, "mock-1.2")
	if err != nil {
		t.Fatal(err)
	}
	validation := ValidateProtected(natural, fragments)
	if !validation.OK {
		t.Fatalf("natural rewrite %q failed validation: %#v", natural, validation)
	}
}

func TestMockUsesPronounsAndWordOrder(t *testing.T) {
	answer := "We will ship 3 units on Friday."
	fragments := ExtractProtected(answer, nil)
	rewritten, err := MockGenerator{}.Generate(answer, "natural", fragments, "mock-1.2")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.ToLower(rewritten), "our team") {
		t.Fatalf("pronoun was not rewritten: %q", rewritten)
	}
	if !strings.HasPrefix(rewritten, "On Friday, ") {
		t.Fatalf("word order was not changed: %q", rewritten)
	}
	if !ValidateProtected(rewritten, fragments).OK {
		t.Fatalf("mock changed protected fragments: %q", rewritten)
	}
}

func containsText(fragments []ProtectedFragment, text string) bool {
	for _, fragment := range fragments {
		if fragment.Text == text {
			return true
		}
	}
	return false
}
