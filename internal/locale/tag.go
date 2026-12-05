package locale

import (
	"errors"
	"strings"
)

// Tag 表示一个语言标签，例如 zh-CN、en_US、de。
// 仅覆盖本服务需要的 language / region 两部分，不做完整 BCP 47 校验。
type Tag struct {
	Language string
	Region   string
}

// ParseTag 接受 zh-CN、zh_CN、en、de-DE 等写法并规范化大小写。
func ParseTag(s string) (Tag, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return Tag{}, errors.New("empty language tag")
	}
	s = strings.ReplaceAll(s, "_", "-")
	parts := strings.Split(s, "-")
	lang := strings.ToLower(parts[0])
	if lang == "" {
		return Tag{}, errors.New("missing language in tag: " + s)
	}
	tag := Tag{Language: lang}
	if len(parts) >= 2 && parts[1] != "" {
		tag.Region = strings.ToUpper(parts[1])
	}
	return tag, nil
}

// String 输出规范化的 language 或 language-REGION 形式。
func (t Tag) String() string {
	if t.Region == "" {
		return t.Language
	}
	return t.Language + "-" + t.Region
}

// MatchKey 用于在规则表中精确查找。
func (t Tag) MatchKey() string { return t.String() }

// LanguageKey 用于退回到仅语言的规则。
func (t Tag) LanguageKey() string { return t.Language }
