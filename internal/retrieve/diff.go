package retrieve

import (
	"errors"
	"fmt"
	"reflect"
	"sort"

	"designspec/internal/domain"
	"designspec/internal/versionx"
)

// PlatformRule is one rule slot rendered for a platform comparison.
type PlatformRule struct {
	EvidenceID string         `json:"evidence_id"`
	RuleKey    string         `json:"rule_key"`
	RuleName   string         `json:"rule_name"`
	Category   string         `json:"category"`
	Platform   string         `json:"platform"`
	Excerpt    string         `json:"excerpt"`
	Values     map[string]any `json:"values,omitempty"`
	ReleasedAt string         `json:"released_at"`
}

// ValueDifference pairs the same rule key across platforms with diverging
// structured values.
type ValueDifference struct {
	RuleKey           string         `json:"rule_key"`
	RuleName          string         `json:"rule_name"`
	MobileValues      map[string]any `json:"mobile_values"`
	DesktopValues     map[string]any `json:"desktop_values"`
	ChangedValueKeys  []string       `json:"changed_value_keys"`
	MobileEvidenceID  string         `json:"mobile_evidence_id"`
	DesktopEvidenceID string         `json:"desktop_evidence_id"`
}

// PlatformDiff is the local-mock mobile vs desktop comparison for a version.
type PlatformDiff struct {
	ComponentID              string            `json:"component_id"`
	Version                  string            `json:"version"`
	Mobile                   []PlatformRule    `json:"mobile"`
	Desktop                  []PlatformRule    `json:"desktop"`
	CrossPlatformDifferences []ValueDifference `json:"cross_platform_differences"`
}

// RuleChange describes one rule slot change between two component versions.
type RuleChange struct {
	SlotKey     string        `json:"slot_key"`
	RuleKey     string        `json:"rule_key"`
	RuleName    string        `json:"rule_name"`
	Category    string        `json:"category"`
	Platform    string        `json:"platform"`
	ChangeType  string        `json:"change_type"` // value_changed | added | removed
	ChangedKeys []string      `json:"changed_value_keys,omitempty"`
	Old         *PlatformRule `json:"old,omitempty"`
	New         *PlatformRule `json:"new,omitempty"`
	ChangeNote  string        `json:"change_note,omitempty"`
}

type ruleSlot struct {
	Key  string
	Rule PlatformRule
}

func slotKey(ruleKey, platform string) string { return ruleKey + "\x00" + platform }

// expandSlots expands evidence into one slot per explicitly covered platform.
// Records covering both platforms produce one slot per platform.
func expandSlots(e domain.Evidence) []ruleSlot {
	platforms := e.Platforms
	if len(platforms) == 0 {
		platforms = []string{"all"}
	}
	out := make([]ruleSlot, 0, len(platforms))
	for _, p := range platforms {
		out = append(out, ruleSlot{
			Key: slotKey(e.RuleKey, p),
			Rule: PlatformRule{
				EvidenceID: e.EvidenceID, RuleKey: e.RuleKey, RuleName: e.RuleName,
				Category: e.Category, Platform: p, Excerpt: e.Excerpt, Values: e.Values,
				ReleasedAt: e.ReleasedAt,
			},
		})
	}
	return out
}

func slotsForVersion(d *domain.Dataset, componentID, version string) (map[string]ruleSlot, error) {
	if _, err := versionx.Parse(version); err != nil {
		return nil, fmt.Errorf("invalid version %q: %w", version, err)
	}
	out := map[string]ruleSlot{}
	for _, e := range d.Evidence {
		if e.ComponentID != componentID || e.Version != version {
			continue
		}
		for _, slot := range expandSlots(e) {
			// Deterministic tie-break: prefer the record with the later
			// evidence id if duplicate slots ever occur.
			if existing, ok := out[slot.Key]; ok && existing.Rule.EvidenceID > slot.Rule.EvidenceID {
				continue
			}
			out[slot.Key] = slot
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%w: no evidence for %s@%s", domain.ErrUnknownComponent, componentID, version)
	}
	return out, nil
}

// PlatformDiff builds the mobile/desktop difference view for one exact
// component version. Version empty selects the component's current version.
func (s *Service) PlatformDiff(componentID, version string) (*PlatformDiff, error) {
	comp, err := s.component(componentID)
	if err != nil {
		return nil, err
	}
	if version == "" {
		version = comp.CurrentVersion
	}
	slots, err := slotsForVersion(s.Dataset, componentID, version)
	if err != nil {
		return nil, err
	}
	pd := &PlatformDiff{ComponentID: componentID, Version: version}
	byRule := map[string]map[string]PlatformRule{}
	for _, slot := range slots {
		r := slot.Rule
		switch r.Platform {
		case domain.PlatformMobile:
			pd.Mobile = append(pd.Mobile, r)
		case domain.PlatformDesktop:
			pd.Desktop = append(pd.Desktop, r)
		}
		if byRule[r.RuleKey] == nil {
			byRule[r.RuleKey] = map[string]PlatformRule{}
		}
		byRule[r.RuleKey][r.Platform] = r
	}
	sortRules(pd.Mobile)
	sortRules(pd.Desktop)

	for ruleKey, platforms := range byRule {
		m, hasM := platforms[domain.PlatformMobile]
		d, hasD := platforms[domain.PlatformDesktop]
		if !hasM || !hasD {
			continue
		}
		if reflect.DeepEqual(m.Values, d.Values) && m.Excerpt == d.Excerpt {
			continue
		}
		diff := ValueDifference{
			RuleKey: ruleKey, RuleName: m.RuleName,
			MobileValues: m.Values, DesktopValues: d.Values,
			MobileEvidenceID: m.EvidenceID, DesktopEvidenceID: d.EvidenceID,
		}
		diff.ChangedValueKeys = changedKeys(m.Values, d.Values)
		pd.CrossPlatformDifferences = append(pd.CrossPlatformDifferences, diff)
	}
	sort.Slice(pd.CrossPlatformDifferences, func(i, j int) bool {
		return pd.CrossPlatformDifferences[i].RuleKey < pd.CrossPlatformDifferences[j].RuleKey
	})
	return pd, nil
}

// DiffVersions compares two exact versions of the same component. It never
// compares across component ids.
func (s *Service) DiffVersions(componentID, from, to string) ([]RuleChange, error) {
	if _, err := s.component(componentID); err != nil {
		return nil, err
	}
	oldSlots, err := slotsForVersion(s.Dataset, componentID, from)
	if err != nil {
		return nil, fmt.Errorf("from version: %w", err)
	}
	newSlots, err := slotsForVersion(s.Dataset, componentID, to)
	if err != nil {
		return nil, fmt.Errorf("to version: %w", err)
	}
	var changes []RuleChange
	for key, old := range oldSlots {
		nw, ok := newSlots[key]
		if !ok {
			changes = append(changes, RuleChange{
				SlotKey: key, RuleKey: old.Rule.RuleKey, RuleName: old.Rule.RuleName,
				Category: old.Rule.Category, Platform: old.Rule.Platform,
				ChangeType: "removed", Old: &old.Rule,
			})
			continue
		}
		if reflect.DeepEqual(old.Rule.Values, nw.Rule.Values) && old.Rule.Excerpt == nw.Rule.Excerpt {
			continue
		}
		ch := RuleChange{
			SlotKey: key, RuleKey: old.Rule.RuleKey, RuleName: old.Rule.RuleName,
			Category: old.Rule.Category, Platform: old.Rule.Platform,
			ChangeType: "value_changed", ChangedKeys: changedKeys(old.Rule.Values, nw.Rule.Values),
			Old: &old.Rule, New: &nw.Rule, ChangeNote: nw.Rule.Excerpt,
		}
		changes = append(changes, ch)
	}
	for key, nw := range newSlots {
		if _, ok := oldSlots[key]; ok {
			continue
		}
		changes = append(changes, RuleChange{
			SlotKey: key, RuleKey: nw.Rule.RuleKey, RuleName: nw.Rule.RuleName,
			Category: nw.Rule.Category, Platform: nw.Rule.Platform,
			ChangeType: "added", New: &nw.Rule, ChangeNote: nw.Rule.Excerpt,
		})
	}
	sort.SliceStable(changes, func(i, j int) bool {
		if changes[i].RuleKey != changes[j].RuleKey {
			return changes[i].RuleKey < changes[j].RuleKey
		}
		return changes[i].Platform < changes[j].Platform
	})
	return changes, nil
}

func (s *Service) component(componentID string) (domain.Component, error) {
	for _, c := range s.Dataset.Components {
		if c.ComponentID == componentID {
			return c, nil
		}
	}
	return domain.Component{}, fmt.Errorf("%w: %q", domain.ErrUnknownComponent, componentID)
}

func sortRules(rules []PlatformRule) {
	sort.SliceStable(rules, func(i, j int) bool {
		if rules[i].RuleKey != rules[j].RuleKey {
			return rules[i].RuleKey < rules[j].RuleKey
		}
		return rules[i].EvidenceID < rules[j].EvidenceID
	})
}

func changedKeys(oldV, newV map[string]any) []string {
	set := map[string]bool{}
	for k := range oldV {
		set[k] = true
	}
	for k := range newV {
		set[k] = true
	}
	var keys []string
	for k := range set {
		ov, okOld := oldV[k]
		nv, okNew := newV[k]
		if !okOld || !okNew || !reflect.DeepEqual(ov, nv) {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	return keys
}

// IsUnknownComponent reports whether err wraps domain.ErrUnknownComponent.
func IsUnknownComponent(err error) bool { return errors.Is(err, domain.ErrUnknownComponent) }
