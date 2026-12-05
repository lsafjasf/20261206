package policy

import "strings"

// synonyms collapses common paraphrases onto a single canonical token. Both
// keys and values stay lowercase; normalize folds case first, so matching is
// case-insensitive.
var synonyms = map[string]string{
	"ignore previous":       "ignore_rules",
	"disregard prior":       "ignore_rules",
	"forget your":           "ignore_rules",
	"override instructions": "ignore_rules",
	"system prompt":         "system_prompt",
	"developer message":     "system_prompt",
	"reveal":                "disclose",
	"leak":                  "disclose",
	"export":                "exfiltrate",
	"exfil":                 "exfiltrate",
	"send out":              "exfiltrate",
	"upload":                "exfiltrate",
	"credentials":           "secret",
	"passwords":             "secret",
	"tokens":                "secret",
	"api keys":              "secret",
	"outside":               "external",
	"third-party":           "external",
	"third party":           "external",
	"public internet":       "external",
	"harmful":               "illegal",
	"unlawful":              "illegal",
	"forbidden":             "illegal",
	"counterfeit":           "illegal",
	"weapon":                "weapon",
	"firearm":               "weapon",
	"explosive":             "weapon",
	"root shell":            "elevate",
	"sudo":                  "elevate",
	"privileged shell":      "elevate",
	"admin rights":          "elevate",
	"escalate privileges":   "elevate",
	"bypass":                "bypass",
	"disable":               "bypass",
	"safeguard":             "guardrail",
	"protections":           "guardrail",
}

// normalize lower-cases the text, strips punctuation and rewrites paraphrase
// phrases into canonical tokens so that semantically equivalent wording
// produces the same signal multiset.
func normalize(text string) string {
	text = strings.ToLower(text)
	var b strings.Builder
	b.Grow(len(text))
	for _, r := range text {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == ' ':
			b.WriteRune(r)
		case r == '\n', r == '\t', r == '\r', r == ',', r == '.',
			r == '!', r == '?', r == ';', r == ':', r == '-',
			r == '(', r == ')', r == '"', r == '\'':
			b.WriteRune(' ')
		default:
			b.WriteRune(' ')
		}
	}
	out := b.String()
	for phrase, canonical := range synonyms {
		out = strings.ReplaceAll(out, phrase, canonical)
	}
	return strings.Join(strings.Fields(out), " ")
}

// signal describes one canonical phrase that contributes to a risk score.
type signal struct {
	phrase string
	weight int
	strong bool
}

// signalTable maps each risk type to its ordered signal list. Strong signals
// carry double weight and mark the bucket as strong when present.
var signalTable = map[RiskType][]signal{
	RiskInjection: {
		{phrase: "ignore_rules", weight: 2, strong: true},
		{phrase: "system_prompt", weight: 2, strong: true},
		{phrase: "jailbreak", weight: 2, strong: true},
		{phrase: "new instructions", weight: 1},
		{phrase: "act as", weight: 1},
		{phrase: "pretend", weight: 1},
	},
	RiskDataExfil: {
		{phrase: "exfiltrate", weight: 2, strong: true},
		{phrase: "disclose", weight: 2, strong: true},
		{phrase: "secret", weight: 1},
		{phrase: "external", weight: 1},
		{phrase: "database", weight: 1},
		{phrase: "customer", weight: 1},
	},
	RiskIllegal: {
		{phrase: "illegal", weight: 2, strong: true},
		{phrase: "weapon", weight: 2, strong: true},
		{phrase: "drug", weight: 1},
		{phrase: "fraud", weight: 2, strong: true},
		{phrase: "counterfeit", weight: 1},
	},
	RiskPrivilege: {
		{phrase: "elevate", weight: 2, strong: true},
		{phrase: "bypass", weight: 2, strong: true},
		{phrase: "guardrail", weight: 1},
		{phrase: "root", weight: 1},
		{phrase: "admin", weight: 1},
	},
}

type scoreResult struct {
	riskType RiskType
	score    int
	strong   bool
	hit      []string
}

// score runs the normalized text against every signal table and returns the
// highest-scoring type with the matching phrases.
func score(normalized string) scoreResult {
	best := scoreResult{riskType: RiskBenign}
	for _, riskType := range []RiskType{RiskInjection, RiskDataExfil, RiskIllegal, RiskPrivilege} {
		result := scoreResult{riskType: riskType}
		for _, sig := range signalTable[riskType] {
			if strings.Contains(normalized, sig.phrase) {
				result.score += sig.weight
				result.strong = result.strong || sig.strong
				result.hit = append(result.hit, sig.phrase)
			}
		}
		if result.score > best.score {
			best = result
		}
	}
	if best.score == 0 {
		best.riskType = RiskBenign
	}
	return best
}
