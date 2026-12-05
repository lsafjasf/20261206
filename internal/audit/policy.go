package audit

import (
	"encoding/json"
	"reflect"
	"sort"
	"strings"

	"actionaudit/internal/model"
)

func ScopeCovers(granted, actual string) bool {
	granted = strings.TrimSpace(granted)
	actual = strings.TrimSpace(actual)
	if granted == "*" {
		return true
	}
	if granted == actual {
		return true
	}
	if hasParentSegment(actual) {
		return false
	}
	if granted == "" {
		return actual == ""
	}
	if strings.HasSuffix(granted, "/**") {
		base := strings.TrimSuffix(granted, "/**")
		return actual == base || strings.HasPrefix(actual, base+"/")
	}
	if strings.HasSuffix(granted, "/*") {
		base := strings.TrimSuffix(granted, "/*")
		return actual == base || strings.HasPrefix(actual, base+"/")
	}
	if strings.HasSuffix(granted, "*") {
		prefix := strings.TrimSuffix(granted, "*")
		return strings.HasPrefix(actual, prefix)
	}
	return false
}

func hasParentSegment(scope string) bool {
	for _, segment := range strings.Split(scope, "/") {
		if segment == ".." {
			return true
		}
	}
	return false
}

func NameMatches(granted, actual string) bool {
	granted = strings.TrimSpace(granted)
	actual = strings.TrimSpace(actual)
	if granted == "*" || granted == "" {
		return true
	}
	return granted == actual
}

func GrantAllows(grant model.Grant, observed model.RunStep) bool {
	if !NameMatches(grant.Tool, observed.Tool) {
		return false
	}
	if !NameMatches(grant.Capability, observed.Capability) {
		return false
	}
	return ScopeCovers(grant.Scope, observed.Scope)
}

func capabilityWithinPlan(planned model.PlanStep, observed model.RunStep) bool {
	if planned.Capability == "" && observed.Capability != "" {
		return false
	}
	if !NameMatches(planned.Capability, observed.Capability) {
		return false
	}
	return ScopeCovers(planned.Scope, observed.Scope)
}

type ParamDiff struct {
	Path    string `json:"path"`
	Kind    string `json:"kind"`
	Planned any    `json:"planned,omitempty"`
	Actual  any    `json:"actual,omitempty"`
}

func DiffParams(planned, actual map[string]any, allowExtra bool) []ParamDiff {
	planned = normalizeMap(planned)
	actual = normalizeMap(actual)
	var diffs []ParamDiff
	walkParams("", planned, actual, allowExtra, &diffs)
	return diffs
}

func walkParams(path string, planned, actual map[string]any, allowExtra bool, diffs *[]ParamDiff) {
	keys := make([]string, 0, len(planned)+len(actual))
	seen := map[string]bool{}
	for key := range planned {
		keys = append(keys, key)
		seen[key] = true
	}
	for key := range actual {
		if !seen[key] {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	for _, key := range keys {
		nextPath := key
		if path != "" {
			nextPath = path + "." + key
		}
		plannedValue, inPlanned := planned[key]
		actualValue, inActual := actual[key]
		switch {
		case !inPlanned:
			if !allowExtra {
				*diffs = append(*diffs, ParamDiff{Path: nextPath, Kind: "extra", Actual: actualValue})
			}
		case !inActual:
			*diffs = append(*diffs, ParamDiff{Path: nextPath, Kind: "missing", Planned: plannedValue})
		default:
			plannedMap, plannedOK := plannedValue.(map[string]any)
			actualMap, actualOK := actualValue.(map[string]any)
			if plannedOK && actualOK {
				walkParams(nextPath, plannedMap, actualMap, allowExtra, diffs)
				continue
			}
			if !equalJSONValue(plannedValue, actualValue) {
				*diffs = append(*diffs, ParamDiff{
					Path:    nextPath,
					Kind:    "changed",
					Planned: plannedValue,
					Actual:  actualValue,
				})
			}
		}
	}
}

func equalJSONValue(a, b any) bool {
	normalizedA, errA := canonicalJSON(normalizeValue(a))
	normalizedB, errB := canonicalJSON(normalizeValue(b))
	if errA != nil || errB != nil {
		return reflect.DeepEqual(a, b)
	}
	return normalizedA == normalizedB
}

func canonicalJSON(value any) (string, error) {
	payload, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	return string(payload), nil
}

func normalizeMap(in map[string]any) map[string]any {
	if in == nil {
		return nil
	}
	out := make(map[string]any, len(in))
	for key, value := range in {
		out[key] = normalizeValue(value)
	}
	return out
}

func normalizeValue(value any) any {
	switch v := value.(type) {
	case nil:
		return nil
	case int:
		return float64(v)
	case int8:
		return float64(v)
	case int16:
		return float64(v)
	case int32:
		return float64(v)
	case int64:
		return float64(v)
	case uint:
		return float64(v)
	case uint8:
		return float64(v)
	case uint16:
		return float64(v)
	case uint32:
		return float64(v)
	case uint64:
		return float64(v)
	case float32:
		return float64(v)
	case map[string]any:
		return normalizeMap(v)
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = normalizeValue(item)
		}
		return out
	}
	return value
}

type effectivePolicy struct {
	Param     model.ParamPolicy
	Tool      model.ToolPolicy
	Advisory  bool
	RuleRefs  []model.RuleRef
	RuleCount int
}

func matchSelector(selectors []string, values ...string) bool {
	if len(selectors) == 0 {
		return true
	}
	for _, selector := range selectors {
		if selector == "*" {
			return true
		}
		for _, value := range values {
			if selector == value {
				return true
			}
		}
	}
	return false
}

func ruleMatchesStep(rule model.Rule, planned *model.PlanStep, observed *model.RunStep) bool {
	var tools []string
	stepIDs := []string{}
	if planned != nil {
		if planned.Tool != "" {
			tools = append(tools, planned.Tool)
		}
		stepIDs = append(stepIDs, planned.ID)
	}
	if observed != nil {
		if observed.Tool != "" {
			tools = append(tools, observed.Tool)
		}
		stepIDs = append(stepIDs, observed.StepID)
	}
	var capabilities []string
	if planned != nil && planned.Capability != "" {
		capabilities = append(capabilities, planned.Capability)
	}
	if observed != nil && observed.Capability != "" {
		capabilities = append(capabilities, observed.Capability)
	}
	if !matchSelector(rule.Tools, tools...) {
		return false
	}
	if !matchSelector(rule.Capabilities, capabilities...) {
		return false
	}
	if len(rule.StepIDs) > 0 {
		found := false
		for _, id := range rule.StepIDs {
			if id == "*" {
				found = true
				break
			}
			for _, value := range stepIDs {
				if id == value {
					found = true
					break
				}
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func RuleMatchesStep(rule model.Rule, planned *model.PlanStep, observed *model.RunStep) bool {
	return ruleMatchesStep(rule, planned, observed)
}
