package locale

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
)

// Kind 标识字段取值类型，决定使用哪套区域规则。
type Kind string

const (
	KindNumber   Kind = "number"
	KindCurrency Kind = "currency"
	KindPercent  Kind = "percent"
	KindDate     Kind = "date"
	KindDateTime Kind = "datetime"
)

// LoadCatalog 从 JSON 文件读取规则目录。
func LoadCatalog(path string) (*RuleCatalog, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var catalog RuleCatalog
	if err := json.Unmarshal(data, &catalog); err != nil {
		return nil, fmt.Errorf("parse rule catalog: %w", err)
	}
	if catalog.Rules == nil {
		catalog.Rules = map[string]Rules{}
	}
	if catalog.DefaultTag == "" {
		return nil, errors.New("rule catalog missing defaultTag")
	}
	if _, ok := catalog.Rules[catalog.DefaultTag]; !ok {
		return nil, errors.New("rule catalog default tag has no rules: " + catalog.DefaultTag)
	}
	return &catalog, nil
}

// Resolve 按 精确标签 → 仅语言 → 默认标签 的顺序回退查找规则。
func (c *RuleCatalog) Resolve(tag Tag) (Rules, error) {
	if r, ok := c.Rules[tag.MatchKey()]; ok {
		return r, nil
	}
	if r, ok := c.Rules[tag.LanguageKey()]; ok {
		return r, nil
	}
	if r, ok := c.Rules[c.DefaultTag]; ok {
		return r, nil
	}
	return Rules{}, errors.New("no rules for tag " + tag.String())
}

// Engine 基于规则目录提供按字段类型分发的格式化。
type Engine struct {
	catalog *RuleCatalog
}

func NewEngine(catalog *RuleCatalog) *Engine {
	return &Engine{catalog: catalog}
}

// Format 按 kind 选择对应规则渲染 raw，返回本地化结果与实际命中的规则标签。
func (e *Engine) Format(tag Tag, kind Kind, raw string) (string, string, error) {
	rules, err := e.catalog.Resolve(tag)
	if err != nil {
		return "", "", err
	}
	var out string
	switch kind {
	case KindNumber:
		out, err = FormatNumber(raw, rules.Number)
	case KindPercent:
		out, err = FormatPercent(raw, rules.Number)
	case KindCurrency:
		out, err = FormatCurrency(raw, rules.Currency)
	case KindDate:
		out, err = FormatDate(raw, rules.Date)
	case KindDateTime:
		out, err = FormatDateTime(raw, rules.Date)
	default:
		return "", "", fmt.Errorf("unsupported field kind: %q", kind)
	}
	if err != nil {
		return "", rules.Tag, err
	}
	return out, rules.Tag, nil
}

// RulesOf 暴露解析后的规则，供服务做选择性重算判断。
func (e *Engine) RulesOf(tag Tag) (Rules, error) {
	return e.catalog.Resolve(tag)
}
