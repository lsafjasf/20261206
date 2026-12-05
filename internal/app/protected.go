package app

import (
	"regexp"
	"sort"
	"strings"
)

type FragmentKind string

const (
	KindEntity     FragmentKind = "entity"
	KindNumber     FragmentKind = "number"
	KindCommitment FragmentKind = "commitment"
	KindCustom     FragmentKind = "custom"
)

type ProtectedFragment struct {
	Text  string       `json:"text"`
	Kind  FragmentKind `json:"kind"`
	Count int          `json:"count"`
}

type FragmentCheck struct {
	Text     string       `json:"text"`
	Kind     FragmentKind `json:"kind"`
	Expected int          `json:"expected"`
	Found    int          `json:"found"`
	OK       bool         `json:"ok"`
}

type Validation struct {
	OK      bool            `json:"ok"`
	Checks  []FragmentCheck `json:"checks"`
	Missing []string        `json:"missing,omitempty"`
	Added   []string        `json:"added,omitempty"`
}

var (
	quotedPattern = regexp.MustCompile(`"[^"\n]{1,80}"|“[^”\n]{1,80}”|「[^」\n]{1,80}」`)
	urlPattern    = regexp.MustCompile(`https?://\S+|[\w.+-]+@[\w.-]+\.[A-Za-z]{2,}`)
	datePattern   = regexp.MustCompile(`\d{4}[-/年]\d{1,2}(?:[-/月]\d{1,2}日?)?|\d{1,2}:\d{2}(?::\d{2})?`)
	numberPattern = regexp.MustCompile(`(?:[$¥€£]\s?)?\d+(?:[.,]\d+)*(?:\s?(?:%|％|天|日|年|月|小时|分钟|秒|周|次|个|人|元|万元|亿元|美元|GB|MB|TB|ms|min|h))?`)
	properPattern = regexp.MustCompile(`[A-Z][A-Za-z0-9]*(?:[.-][A-Za-z0-9]+)*`)
)

var commitmentTerms = []string{
	"无条件", "不晚于", "不会", "绝不", "保证", "承诺", "确保", "必须", "一定", "免费", "退款", "保修",
	"guarantee", "guaranteed", "promise", "commit", "must", "shall", "ensure", "no later than", "refund", "free", "warranty",
}

var nonEntityWords = map[string]bool{
	"we": true, "our": true, "you": true, "your": true, "i": true, "the": true, "a": true, "an": true,
	"this": true, "that": true, "these": true, "those": true, "in": true, "on": true, "at": true,
	"for": true, "to": true, "from": true, "by": true, "with": true, "within": true, "and": true,
	"but": true, "or": true, "if": true, "then": true, "it": true, "is": true, "are": true,
	"our team": true, "your team": true, "the team": true, "the author": true,
}

func ExtractProtected(text string, explicit []string) []ProtectedFragment {
	byKey := make(map[string]*ProtectedFragment)
	add := func(value string, kind FragmentKind, count int) {
		value = strings.TrimSpace(value)
		if value == "" || count <= 0 {
			return
		}
		if existing, ok := byKey[value]; ok {
			if existing.Kind == KindCustom && kind != KindCustom {
				existing.Kind = kind
			}
			if count > existing.Count {
				existing.Count = count
			}
			return
		}
		byKey[value] = &ProtectedFragment{Text: value, Kind: kind, Count: count}
	}

	for _, value := range explicit {
		if count := strings.Count(text, value); count > 0 {
			add(value, KindCustom, count)
		}
	}
	for _, match := range datePattern.FindAllString(text, -1) {
		add(match, KindNumber, strings.Count(text, match))
	}
	for _, match := range numberPattern.FindAllString(text, -1) {
		add(match, KindNumber, strings.Count(text, match))
	}
	for _, match := range urlPattern.FindAllString(text, -1) {
		add(match, KindEntity, strings.Count(text, match))
	}
	for _, match := range quotedPattern.FindAllString(text, -1) {
		add(match, KindEntity, strings.Count(text, match))
	}
	for _, match := range properPattern.FindAllString(text, -1) {
		if nonEntityWords[strings.ToLower(match)] || strings.Contains(match, "http") {
			continue
		}
		add(match, KindEntity, strings.Count(text, match))
	}
	for _, term := range commitmentTerms {
		if count := countTerm(text, term); count > 0 {
			add(term, KindCommitment, count)
		}
	}

	fragments := make([]ProtectedFragment, 0, len(byKey))
	for _, fragment := range byKey {
		fragments = append(fragments, *fragment)
	}
	sort.Slice(fragments, func(i, j int) bool {
		if fragments[i].Count != fragments[j].Count {
			return fragments[i].Count > fragments[j].Count
		}
		if len(fragments[i].Text) != len(fragments[j].Text) {
			return len(fragments[i].Text) > len(fragments[j].Text)
		}
		return fragments[i].Text < fragments[j].Text
	})
	return fragments
}

func countTerm(text, term string) int {
	if term == "" {
		return 0
	}
	if strings.ContainsFunc(term, func(r rune) bool { return r < 128 }) {
		return countWord(text, term)
	}
	return strings.Count(text, term)
}

func countWord(text, word string) int {
	pattern := regexp.MustCompile(`(?i)\b` + regexp.QuoteMeta(word) + `\b`)
	return len(pattern.FindAllStringIndex(text, -1))
}

func ValidateProtected(candidate string, expected []ProtectedFragment) Validation {
	result := Validation{OK: true, Checks: make([]FragmentCheck, 0, len(expected))}
	for _, fragment := range expected {
		found := strings.Count(candidate, fragment.Text)
		if fragment.Kind == KindCommitment && countTerm(candidate, fragment.Text) > found {
			found = countTerm(candidate, fragment.Text)
		}
		check := FragmentCheck{
			Text: fragment.Text, Kind: fragment.Kind,
			Expected: fragment.Count, Found: found, OK: found >= fragment.Count,
		}
		result.Checks = append(result.Checks, check)
		if !check.OK {
			result.OK = false
			result.Missing = append(result.Missing, fragment.Text)
		}
	}

	addedFragments := ExtractProtected(candidate, nil)
	for _, fragment := range addedFragments {
		if fragment.Kind == KindCustom {
			continue
		}
		if !containsFragment(expected, fragment) {
			result.OK = false
			result.Added = append(result.Added, fragment.Kind.String()+": "+fragment.Text)
		}
	}
	if len(result.Missing) > 0 {
		sort.Strings(result.Missing)
	}
	if len(result.Added) > 0 {
		sort.Strings(result.Added)
	}
	return result
}

func containsFragment(fragments []ProtectedFragment, target ProtectedFragment) bool {
	for _, fragment := range fragments {
		if fragment.Text == target.Text && fragment.Kind == target.Kind {
			return true
		}
	}
	return false
}

func (k FragmentKind) String() string {
	return string(k)
}
