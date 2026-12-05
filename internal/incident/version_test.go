package incident

import "testing"

func TestParseAndCompareVersion(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"1.8.2", "1.8.2", 0},
		{"v1.8.2", "1.8.3", -1},
		{"2.1.0", "1.8.5", 1},
		{"1.8.5-rc1", "1.8.5", -1},
		{"1.8", "1.8.0", 0},
	}
	for _, tc := range cases {
		va, err := ParseVersion(tc.a)
		if err != nil {
			t.Fatalf("ParseVersion(%q) 出错: %v", tc.a, err)
		}
		vb, err := ParseVersion(tc.b)
		if err != nil {
			t.Fatalf("ParseVersion(%q) 出错: %v", tc.b, err)
		}
		if got := va.Compare(vb); got != tc.want {
			t.Errorf("Compare(%q,%q)=%d, 期望 %d", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestRelate(t *testing.T) {
	ev, _ := ParseVersion("1.8.2")
	pairs := []struct {
		candidate string
		relation  VersionRelation
		minScore  float64
	}{
		{"1.8.2", VersionSame, 1},
		{"1.8.5", VersionSameMinor, 0.8},
		{"1.5.0", VersionSameMajor, 0.5},
		{"2.1.0", VersionIncompatible, 0.15},
	}
	for _, p := range pairs {
		cv, _ := ParseVersion(p.candidate)
		rel, score := Relate(ev, cv)
		if rel != p.relation || score != p.minScore {
			t.Errorf("Relate(1.8.2,%s)=(%s,%.2f), 期望 (%s,%.2f)",
				p.candidate, rel, score, p.relation, p.minScore)
		}
	}
}

func TestParseVersionInvalid(t *testing.T) {
	for _, bad := range []string{"", "abc", "1.x.0"} {
		if _, err := ParseVersion(bad); err == nil {
			t.Errorf("ParseVersion(%q) 应当失败", bad)
		}
	}
}
