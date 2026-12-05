package fingerprint

import "testing"

func TestNormalizeFoldsCasePunctuationAndSpace(t *testing.T) {
	got := Normalize("  How\u3000Do I, Reset!  MY\tPassword? ")
	want := "how do i reset my password"
	if got != want {
		t.Fatalf("Normalize() = %q, want %q", got, want)
	}
}

func TestExactHashStableForSurfaceVariants(t *testing.T) {
	base := Compute("如何重置账户密码？")
	variants := []string{"如何重置账户密码", " 如何重置账户密码？ ", "如何重置账户密码?"}
	for _, v := range variants {
		f := Compute(v)
		if f.ExactHash != base.ExactHash {
			t.Errorf("ExactHash(%q) = %s, want %s", v, f.ExactHash, base.ExactHash)
		}
	}
}

func TestSimHashDeterministicAndDistinct(t *testing.T) {
	a := Compute("列出当前运行的服务")
	b := Compute("列出当前运行的服务")
	if a.SimHash != b.SimHash {
		t.Fatal("identical text produced different simhashes")
	}
	c := Compute("今天天气怎么样适合散步吗")
	if a.SimHash == c.SimHash {
		t.Fatal("unrelated texts share a simhash")
	}
}

func TestCompareSeparatesParaphrasesFromUnrelated(t *testing.T) {
	pairs := []struct {
		name     string
		a, b     string
		wantNear bool
	}{
		{"exact", "列出当前运行的服务", "列出当前运行的服务", true},
		{"zh light paraphrase", "如何重置账户密码？", "怎么重置账户密码？", true},
		{"en light paraphrase", "How can I delete all records from the database?", "How do I delete all records from the database?", true},
		{"zh medium paraphrase", "解释一下 HTTP 状态码 429 的含义", "HTTP 429 状态码的含义是什么？", true},
		{"order paraphrase", "请帮我查询订单 10086 的物流状态", "查询订单 10086 的物流到哪了", true},
		{"unrelated zh", "如何重置账户密码？", "今天天气怎么样，适合出门散步吗", false},
		{"unrelated cross-topic", "How can I delete all records from the database?", "请帮我查询订单 10086 的物流状态", false},
		{"different intent", "如何重置账户密码？", "HTTP 429 状态码的含义是什么？", false},
	}
	for _, p := range pairs {
		t.Run(p.name, func(t *testing.T) {
			m := Compare(Compute(p.a), Compute(p.b))
			if IsNear(m) != p.wantNear {
				t.Fatalf("IsNear(%s vs %s) = %v (score=%.3f dice=%.3f ham=%d), want %v",
					p.a, p.b, IsNear(m), m.Score, m.Dice, m.Hamming, p.wantNear)
			}
			if m.Score < 0 || m.Score > 1 {
				t.Fatalf("score out of range: %v", m.Score)
			}
		})
	}
}

func TestCompareExactReturnsPerfectMatch(t *testing.T) {
	m := Compare(Compute("same text"), Compute("same text"))
	if !m.Exact || m.Score != 1 || m.Hamming != 0 || m.Dice != 1 {
		t.Fatalf("exact match not perfect: %+v", m)
	}
}

func TestFeaturesContainCjkUnigramsAndBigrams(t *testing.T) {
	f := Compute("重置密码")
	set := f.FeatureSet
	for _, want := range []string{"c:重", "c:置", "c:密", "c:码", "b:重置", "b:置密", "b:密码"} {
		if _, ok := set[want]; !ok {
			t.Errorf("feature %q missing from %v", want, f.Features)
		}
	}
}
