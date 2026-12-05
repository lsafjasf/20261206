package service

import (
	"errors"
	"fmt"

	"localesvc/internal/locale"
	"localesvc/internal/store"
)

// Field 是一次检查请求的输入字段。
type Field struct {
	ID     string
	Locale string
	Kind   locale.Kind
	Raw    string
}

// FieldResult 并列展示原值与本地化结果，附带版本与例外信息。
type FieldResult struct {
	ID          string `json:"id"`
	Locale      string `json:"locale"`
	Kind        string `json:"kind"`
	Raw         string `json:"raw"`
	Localized   string `json:"localized"`
	MatchedRule string `json:"matchedRule"`
	Version     int    `json:"version"`
	Manual      bool   `json:"manual"`
	Reused      bool   `json:"reused"`
}

// Service 编排格式化引擎与版本仓库。
type Service struct {
	engine *locale.Engine
	store  *store.Store
}

func New(engine *locale.Engine, st *store.Store) *Service {
	return &Service{engine: engine, store: st}
}

// Check 按语言与地区检查字段：已有同原值同规则的版本则复用，否则追加新版本。
func (s *Service) Check(f Field) (FieldResult, error) {
	tag, err := locale.ParseTag(f.Locale)
	if err != nil {
		return FieldResult{}, err
	}
	if f.ID == "" {
		return FieldResult{}, errors.New("field id is required")
	}

	if existing, ok := s.store.Get(f.ID); ok {
		latest, err := s.store.Latest(f.ID)
		if err != nil {
			return FieldResult{}, err
		}
		if latest.Raw == f.Raw && existing.Locale == f.Locale && existing.Kind == string(f.Kind) {
			return resultOf(existing, latest, true), nil
		}
	}

	localized, matched, err := s.engine.Format(tag, f.Kind, f.Raw)
	if err != nil {
		return FieldResult{}, fmt.Errorf("format %s: %w", f.ID, err)
	}
	entry := s.store.AppendVersion(f.ID, tag.String(), string(f.Kind), store.Version{
		Raw:         f.Raw,
		Localized:   localized,
		MatchedRule: matched,
		Manual:      false,
		Reason:      "auto-format",
	})
	return resultOf(entry, entry.CurrentVersion(), false), nil
}

func resultOf(e *store.Entry, v store.Version, reused bool) FieldResult {
	return FieldResult{
		ID:          e.ID,
		Locale:      e.Locale,
		Kind:        e.Kind,
		Raw:         v.Raw,
		Localized:   v.Localized,
		MatchedRule: v.MatchedRule,
		Version:     v.Version,
		Manual:      v.Manual,
		Reused:      reused,
	}
}
