package app

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

type ModelInfo struct {
	ID          string   `json:"id"`
	Label       string   `json:"label"`
	Description string   `json:"description"`
	Features    []string `json:"features"`
	Default     bool     `json:"default"`
}

func AvailableModels() []ModelInfo {
	return []ModelInfo{
		{ID: "mock-1.0", Label: "Mock 1.0", Description: "词典级同义替换", Features: []string{"同义词"}, Default: false},
		{ID: "mock-1.1", Label: "Mock 1.1", Description: "同义替换与代词改写", Features: []string{"同义词", "代词替换"}, Default: false},
		{ID: "mock-1.2", Label: "Mock 1.2", Description: "本地确定性改写，含语序变化", Features: []string{"同义词", "代词替换", "语序变化"}, Default: true},
	}
}

func SupportedModel(id string) bool {
	for _, model := range AvailableModels() {
		if model.ID == id {
			return true
		}
	}
	return false
}

type MockGenerator struct{}

func (MockGenerator) Generate(answer, variant string, protected []ProtectedFragment, modelVersion string) (string, error) {
	if !SupportedModel(modelVersion) {
		return "", fmt.Errorf("unsupported model version %q", modelVersion)
	}
	masked, restore := maskProtected(answer, protected)
	options := optionsForVariant(variant, modelVersion)

	if options.pronouns {
		masked = replacePronouns(masked)
	}
	if options.synonyms {
		masked = replaceSynonyms(masked, variant)
	}
	if options.order {
		masked = reorder(masked)
	}
	result := restore(masked)
	if strings.TrimSpace(result) == "" {
		return "", fmt.Errorf("generator produced an empty answer")
	}
	if result == answer {
		if hasHan(answer) {
			result = "换言之，" + result
		} else {
			result = "In other words, " + lowerFirst(result)
		}
	}
	return result, nil
}

type generatorOptions struct {
	synonyms bool
	pronouns bool
	order    bool
}

func optionsForVariant(variant, modelVersion string) generatorOptions {
	lower := strings.ToLower(variant)
	options := generatorOptions{synonyms: true, pronouns: modelVersion != "mock-1.0"}
	options.order = modelVersion == "mock-1.2"
	if strings.Contains(lower, "concise") || strings.Contains(lower, "简洁") {
		options.pronouns = false
	}
	if options.order && (strings.Contains(lower, "formal") || strings.Contains(lower, "concise") || strings.Contains(lower, "正式") || strings.Contains(lower, "简洁")) {
		options.order = false
	}
	return options
}

func maskProtected(text string, fragments []ProtectedFragment) (string, func(string) string) {
	type maskedFragment struct {
		original string
		token    string
	}
	ordered := append([]ProtectedFragment(nil), fragments...)
	sort.Slice(ordered, func(i, j int) bool {
		if len(ordered[i].Text) != len(ordered[j].Text) {
			return len(ordered[i].Text) > len(ordered[j].Text)
		}
		return ordered[i].Text < ordered[j].Text
	})
	maskedFragments := make([]maskedFragment, 0, len(ordered))
	seen := make(map[string]bool)
	for _, fragment := range ordered {
		if fragment.Text == "" || seen[fragment.Text] {
			continue
		}
		seen[fragment.Text] = true
		maskedFragments = append(maskedFragments, maskedFragment{
			original: fragment.Text,
			token:    fmt.Sprintf("\uE000%d\uE001", len(maskedFragments)),
		})
	}
	masked := text
	for _, fragment := range maskedFragments {
		masked = strings.ReplaceAll(masked, fragment.original, fragment.token)
	}
	restore := func(value string) string {
		for _, fragment := range maskedFragments {
			value = strings.ReplaceAll(value, fragment.token, fragment.original)
		}
		return value
	}
	return masked, restore
}

var chineseSynonymPairs = [][2]string{
	{"提供", "给出"}, {"使用", "采用"}, {"允许", "支持"}, {"帮助", "协助"},
	{"建议", "推荐"}, {"快速", "迅速"}, {"简单", "简便"}, {"立即", "马上"},
	{"因为", "由于"}, {"所以", "因此"}, {"目前", "当前"}, {"可以", "能够"}, {"进行", "开展"},
}

var chineseFormalSynonymPairs = [][2]string{
	{"提供", "予以提供"}, {"使用", "采用"}, {"允许", "准许"}, {"帮助", "协助"},
	{"建议", "建议"}, {"快速", "迅速"}, {"简单", "简明"}, {"立即", "即刻"},
	{"交付", "呈交"}, {"目前", "现时"}, {"可以", "可"}, {"进行", "开展"},
}

var chineseConciseSynonymPairs = [][2]string{
	{"提供", "给"}, {"使用", "用"}, {"允许", "可"}, {"帮助", "帮"},
	{"建议", "提议"}, {"快速", "快"}, {"简单", "易"}, {"立即", "即"},
	{"因为", "因"}, {"所以", "故"}, {"目前", "现"}, {"可以", "可"}, {"进行", "做"},
}

var englishSynonyms = map[string]string{
	"provide": "offer", "use": "employ", "allow": "enable", "help": "assist",
	"suggest": "recommend", "quick": "swift", "simple": "straightforward",
	"because": "since", "also": "additionally", "show": "demonstrate",
	"start": "begin", "end": "finish", "purchase": "buy", "need": "require",
}

var englishFormalSynonyms = map[string]string{
	"provide": "furnish", "use": "utilize", "allow": "permit", "help": "assist",
	"quick": "prompt", "simple": "straightforward", "start": "commence", "end": "conclude",
}

var englishConciseSynonyms = map[string]string{
	"provide": "give", "use": "use", "allow": "let", "help": "aid",
	"suggest": "propose", "quick": "fast", "simple": "easy", "purchase": "buy",
}

var chinesePronouns = [][2]string{
	{"我们", "本团队"}, {"你们", "各位"}, {"他们", "对方"}, {"她们", "对方"},
	{"您", "阁下"}, {"你", "阁下"}, {"我", "本人"}, {"它", "该对象"},
}

var englishPronouns = map[string]string{
	"We": "Our team", "we": "our team", "You": "Your team", "you": "your team",
	"I": "the author", "They": "The team", "they": "the team",
}

func replacePronouns(text string) string {
	for _, pair := range chinesePronouns {
		text = strings.ReplaceAll(text, pair[0], pair[1])
	}
	text = replaceWords(text, englishPronouns)
	return text
}

func replaceSynonyms(text, variant string) string {
	lower := strings.ToLower(variant)
	pairs, english := chineseSynonymPairs, englishSynonyms
	switch {
	case strings.Contains(lower, "formal") || strings.Contains(lower, "正式"):
		pairs, english = chineseFormalSynonymPairs, englishFormalSynonyms
	case strings.Contains(lower, "concise") || strings.Contains(lower, "简洁"):
		pairs, english = chineseConciseSynonymPairs, englishConciseSynonyms
	}
	for _, pair := range pairs {
		text = strings.ReplaceAll(text, pair[0], pair[1])
	}
	text = replaceWords(text, english)
	return text
}

func replaceWords(text string, replacements map[string]string) string {
	keys := make([]string, 0, len(replacements))
	for key := range replacements {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool { return len(keys[i]) > len(keys[j]) })
	for _, key := range keys {
		pattern := regexp.MustCompile(`\b` + regexp.QuoteMeta(key) + `\b`)
		text = pattern.ReplaceAllString(text, replacements[key])
	}
	return text
}

func reorder(text string) string {
	text = frontTimeExpression(text)
	text = swapAdjectives(text)
	return text
}

func frontTimeExpression(text string) string {
	placeholder := `\x{E000}\d+\x{E001}`
	chinese := regexp.MustCompile(`在\s?` + placeholder + `(?:\s*(?:内|前|后|期间))?`)
	english := regexp.MustCompile(`(?i)\b(within|in|by|on|at)\s+` + placeholder)
	if location := chinese.FindStringIndex(text); location != nil {
		expression := text[location[0]:location[1]]
		rest := strings.TrimSpace(text[:location[0]] + text[location[1]:])
		return expression + "，" + rest
	}
	if location := english.FindStringIndex(text); location != nil {
		expression := text[location[0]:location[1]]
		rest := strings.TrimSpace(text[:location[0]] + text[location[1]:])
		expression = upperFirst(expression)
		return expression + ", " + lowerFirst(rest)
	}
	return text
}

func swapAdjectives(text string) string {
	chinese := regexp.MustCompile(`([\p{Han}]{2,6})(且|、)([\p{Han}]{2,6})`)
	english := regexp.MustCompile(`\b([A-Za-z]{3,10})\s+(and|but)\s+([A-Za-z]{3,10})\b`)
	if match := chinese.FindStringSubmatchIndex(text); match != nil {
		a, joiner, b := text[match[2]:match[3]], text[match[4]:match[5]], text[match[6]:match[7]]
		return text[:match[0]] + b + joiner + a + text[match[1]:]
	}
	if match := english.FindStringSubmatchIndex(text); match != nil {
		a, joiner, b := text[match[2]:match[3]], text[match[4]:match[5]], text[match[6]:match[7]]
		return text[:match[0]] + b + " " + joiner + " " + a + text[match[1]:]
	}
	return text
}

func hasHan(text string) bool {
	return strings.IndexFunc(text, func(r rune) bool { return unicode.Is(unicode.Han, r) }) >= 0
}

func upperFirst(text string) string {
	if text == "" {
		return text
	}
	r, size := utf8.DecodeRuneInString(text)
	return string(unicode.ToUpper(r)) + text[size:]
}

func lowerFirst(text string) string {
	if text == "" {
		return text
	}
	r, size := utf8.DecodeRuneInString(text)
	return string(unicode.ToLower(r)) + text[size:]
}
