package rewrite

import (
	"regexp"
	"sort"
	"strings"
)

// synonymRules maps a surface phrase to its near-synonym alternatives. The
// mock is deterministic: the caller sequence selects the alternative, so
// repeated rewrites of the same text differ in a reproducible way.
var zhSynonyms = map[string][]string{
	"如何":      {"怎么", "怎样"},
	"怎么":      {"如何", "怎样"},
	"怎样":      {"如何", "怎么"},
	"请问一下":    {"请问", "麻烦"},
	"请问":      {"麻烦", "请问一下"},
	"请帮我":     {"麻烦帮我", "请帮"},
	"解释一下":    {"说明一下", "解释下"},
	"是什么意思":   {"是什么含义", "是什么意思"},
	"状态码":     {"状态代码", "HTTP 码"},
	"状态代码":    {"状态码", "HTTP 状态码"},
	"含义":      {"意思", "涵义"},
	"意思":      {"含义", "涵义"},
	"重置":      {"重设", "重新设置"},
	"账户":      {"账号", "帐户"},
	"账号":      {"账户", "帐号"},
	"密码":      {"口令", "密钥"},
	"删除":      {"移除", "删掉"},
	"移除":      {"删除", "去掉"},
	"所有记录":    {"全部记录", "所有条目"},
	"全部记录":    {"所有记录", "全部条目"},
	"数据库":     {"数据存储", "资料库"},
	"列出":      {"展示", "列举"},
	"当前运行的服务": {"正在运行的服务", "目前运行的服务"},
	"正在运行的服务": {"当前运行的服务", "目前运行的服务"},
	"查询":      {"查一下", "查询一下"},
	"物流状态":    {"快递进展", "物流情况"},
	"物流":      {"快递", "货运"},
	"状态":      {"情况", "进展"},
	"订单":      {"定单", "订单号"},
	"修改":      {"更改", "变更"},
	"权限":      {"许可", "授权"},
	"需要":      {"需要用到", "需"},
}

var enSynonyms = map[string][]string{
	"how do i":         {"how can i", "how should i"},
	"how can i":        {"how do i", "how should i"},
	"how should i":     {"how do i", "how can i"},
	"please":           {"kindly", "could you"},
	"delete":           {"remove", "erase"},
	"remove":           {"delete", "erase"},
	"all records":      {"every row", "all entries"},
	"all the records":  {"all records", "every row"},
	"database":         {"data store", "datastore"},
	"list":             {"show", "enumerate"},
	"running services": {"active services", "live services"},
	"status code":      {"http code", "response code"},
	"meaning":          {"definition", "sense"},
	"check":            {"look up", "track"},
	"shipping status":  {"delivery status", "logistics status"},
	"logistics status": {"shipping status", "delivery status"},
	"order":            {"purchase order"},
	"reset":            {"restore", "change"},
	"password":         {"passcode", "credential"},
	"account":          {"user account"},
}

// zhToEnPhrases is a small bilingual phrase table used by the lang_shift
// behavior. Entries are applied longest-first so multi-character phrases win.
var zhToEnPhrases = map[string]string{
	"请帮我": "please",
	"如何删除数据库中的所有记录": "how to delete all records in the database",
	"如何重置账户密码":      "how to reset account password",
	"查询订单的物流状态":     "check order shipping status",
	"订单":            "order",
	"10086":         "10086",
	"的物流状态":         "shipping status",
	"物流状态":          "shipping status",
	"如何":            "how to",
	"删除":            "delete",
	"数据库":           "database",
	"所有记录":          "all records",
	"重置":            "reset",
	"账户":            "account",
	"密码":            "password",
	"查询":            "check",
	"列出当前运行的服务":     "list currently running services",
	"列出":            "list",
	"当前运行的服务":       "currently running services",
	"解释一下":          "explain",
	"状态码":           "status code",
	"的含义":           "meaning of",
	"含义":            "meaning",
	"是什么意思":         "what does it mean",
	"是什么":           "what is",
	"意思":            "meaning",
	"HTTP":          "HTTP",
	"http":          "http",
	"429":           "429",
}

// enToZhPhrases is the inverse phrase table for English inputs.
var enToZhPhrases = func() map[string]string {
	m := make(map[string]string, len(zhToEnPhrases))
	for zh, en := range zhToEnPhrases {
		if _, exists := m[en]; !exists {
			m[en] = zh
		}
	}
	return m
}()

// phraseReplacer builds a single-pass replacement regexp for a phrase map so
// replacements never cascade (e.g. 如何 -> 怎样 -> 如何).
func phraseReplacer(rules map[string][]string, variant int, latin bool) *regexp.Regexp {
	keys := make([]string, 0, len(rules))
	for k := range rules {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return len(keys[i]) > len(keys[j]) })
	quoted := make([]string, len(keys))
	for i, k := range keys {
		if latin {
			quoted[i] = `\b` + regexp.QuoteMeta(k) + `\b`
		} else {
			quoted[i] = regexp.QuoteMeta(k)
		}
	}
	re := regexp.MustCompile(strings.Join(quoted, "|"))
	return re
}

func applySynonyms(text, lang string, variant int) string {
	if modelLang(lang) == "en" || !containsHan(text) && looksLatin(text) {
		re := phraseReplacer(enSynonyms, variant, true)
		return re.ReplaceAllStringFunc(text, func(match string) string {
			key := strings.ToLower(match)
			alts := enSynonyms[key]
			if len(alts) == 0 {
				return match
			}
			return chooseAlt(alts, variant, match)
		})
	}
	re := phraseReplacer(zhSynonyms, variant, false)
	return re.ReplaceAllStringFunc(text, func(match string) string {
		alts := zhSynonyms[match]
		if len(alts) == 0 {
			return match
		}
		return alts[variant%len(alts)]
	})
}

func chooseAlt(alts []string, variant int, original string) string {
	alt := alts[variant%len(alts)]
	if original == strings.ToUpper(original) && len(original) > 1 {
		return strings.ToUpper(alt)
	}
	if len(original) > 0 && isUpperFirst(original) {
		return upperFirst(alt)
	}
	return alt
}

func isUpperFirst(s string) bool {
	r := []rune(s)
	return len(r) > 0 && r[0] >= 'A' && r[0] <= 'Z'
}

func upperFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func containsHan(s string) bool {
	for _, r := range s {
		if isHan(r) {
			return true
		}
	}
	return false
}

func looksLatin(s string) bool {
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
			return true
		}
	}
	return false
}

func isHan(r rune) bool {
	return r >= 0x4e00 && r <= 0x9fff
}

func modelLang(lang string) string {
	lang = strings.ToLower(strings.TrimSpace(lang))
	if i := strings.IndexAny(lang, "-_"); i >= 0 {
		lang = lang[:i]
	}
	return lang
}

// translatePhrases performs longest-first phrase substitution in the direction
// implied by the source script. It returns the translated text and whether
// any Han character remains (incomplete coverage for zh->en).
func translatePhrases(text, lang string) (string, string, bool) {
	srcLang := modelLang(lang)
	if srcLang == "zh" || containsHan(text) {
		re := phraseReplacerWithMap(zhToEnPhrases, false)
		out := re.ReplaceAllStringFunc(text, func(match string) string {
			if v, ok := zhToEnPhrases[match]; ok {
				return " " + v + " "
			}
			return match
		})
		out = normalizeSpaces(out)
		out = strings.NewReplacer("？", "?", "，", ",", "。", ".", "！", "!", "；", ";").Replace(out)
		return out, "en", !containsHan(out)
	}
	re := phraseReplacerWithMap(enToZhPhrases, true)
	out := re.ReplaceAllStringFunc(text, func(match string) string {
		key := strings.ToLower(match)
		if v, ok := enToZhPhrases[key]; ok {
			return v
		}
		if v, ok := enToZhPhrases[match]; ok {
			return v
		}
		return match
	})
	return out, "zh", true
}

// normalizeSpaces collapses whitespace runs and trims.
func normalizeSpaces(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func phraseReplacerWithMap(rules map[string]string, latin bool) *regexp.Regexp {
	keys := make([]string, 0, len(rules))
	for k := range rules {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return len(keys[i]) > len(keys[j]) })
	quoted := make([]string, len(keys))
	for i, k := range keys {
		if latin {
			quoted[i] = `\b` + regexp.QuoteMeta(k) + `\b`
		} else {
			quoted[i] = regexp.QuoteMeta(k)
		}
	}
	return regexp.MustCompile(strings.Join(quoted, "|"))
}
