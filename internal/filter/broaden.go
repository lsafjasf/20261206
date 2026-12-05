package filter

import (
	"fmt"
	"sort"
	"strconv"

	"retrievalplan/internal/domain"
)

func InherentBroad(conditions []domain.Condition) []domain.BroadCondition {
	broad := make([]domain.BroadCondition, 0)
	for _, condition := range conditions {
		var reasons []string
		if condition.Broad {
			reasons = append(reasons, "explicitly marked broad by the analyst")
		}
		switch condition.Operator {
		case domain.OpContains:
			reasons = append(reasons, "substring matching can expand the candidate set")
		case domain.OpPrefix:
			reasons = append(reasons, "prefix matching can expand the candidate set")
		case domain.OpExists:
			reasons = append(reasons, "existence matching does not bound values")
		case domain.OpIn:
			if len(condition.Values) >= 8 {
				reasons = append(reasons, fmt.Sprintf("multi-value filter contains %d values", len(condition.Values)))
			}
		case domain.OpGTE, domain.OpLTE:
			if condition.Field == "created_at" {
				reasons = append(reasons, "a one-sided time bound leaves the other side open")
			}
		}
		if len(reasons) == 0 {
			continue
		}
		broad = append(broad, domain.BroadCondition{
			Fingerprint: ConditionFingerprint(condition),
			FilterID:    condition.ID,
			Field:       condition.Field,
			Operator:    condition.Operator,
			Values:      append([]string(nil), condition.Values...),
			Reasons:     reasons,
			Source:      "filter",
		})
	}
	return broad
}

func CompareConditions(base, next []domain.Condition) ([]domain.FilterChange, []domain.BroadCondition) {
	type pair struct {
		before domain.Condition
		after  domain.Condition
	}
	baseByID := make(map[string]domain.Condition, len(base))
	nextByID := make(map[string]domain.Condition, len(next))
	for _, condition := range base {
		baseByID[condition.ID] = condition
	}
	for _, condition := range next {
		nextByID[condition.ID] = condition
	}

	var changes []domain.FilterChange
	var broad []domain.BroadCondition
	var pairs []pair
	for id, before := range baseByID {
		after, ok := nextByID[id]
		if !ok {
			changes = append(changes, removedChange(before))
			broad = append(broad, removedBroad(before))
			continue
		}
		if !sameCondition(before, after) {
			pairs = append(pairs, pair{before, after})
		}
	}
	for id, after := range nextByID {
		if _, ok := baseByID[id]; !ok {
			changes = append(changes, domain.FilterChange{
				Kind: "added", FilterID: id, Field: after.Field,
				After: cloneCondition(after),
			})
		}
	}

	for _, item := range pairs {
		reason := weakeningReasons(item.before, item.after)
		change := domain.FilterChange{
			Kind: "changed", FilterID: item.after.ID, Field: item.after.Field,
			Before: cloneCondition(item.before), After: cloneCondition(item.after),
		}
		if len(reason) > 0 {
			change.Broadening = true
			change.Reasons = reason
			broad = append(broad, domain.BroadCondition{
				Fingerprint: ConditionFingerprint(item.after),
				FilterID:    item.after.ID,
				Field:       item.after.Field,
				Operator:    item.after.Operator,
				Values:      append([]string(nil), item.after.Values...),
				Reasons:     reason,
				Source:      "weakened_filter",
			})
		}
		changes = append(changes, change)
	}
	sort.Slice(changes, func(i, j int) bool {
		if changes[i].Field != changes[j].Field {
			return changes[i].Field < changes[j].Field
		}
		return changes[i].FilterID < changes[j].FilterID
	})
	return changes, DeduplicateBroad(broad)
}

func removedChange(condition domain.Condition) domain.FilterChange {
	return domain.FilterChange{
		Kind: "removed", FilterID: condition.ID, Field: condition.Field,
		Before: cloneCondition(condition), Broadening: true,
		Reasons: []string{"removing a restriction can enlarge the result set"},
	}
}

func removedBroad(condition domain.Condition) domain.BroadCondition {
	return domain.BroadCondition{
		Fingerprint: "removed:" + ConditionFingerprint(condition),
		FilterID:    condition.ID,
		Field:       condition.Field,
		Operator:    condition.Operator,
		Values:      append([]string(nil), condition.Values...),
		Reasons:     []string{"filter was removed relative to the parent version"},
		Source:      "removed_filter",
	}
}

func weakeningReasons(before, after domain.Condition) []string {
	var reasons []string
	if before.Field != after.Field {
		return []string{"filter changed to a different field"}
	}
	if isWeakerOperator(before.Operator, after.Operator) {
		reasons = append(reasons, fmt.Sprintf("operator changed from %s to %s", before.Operator, after.Operator))
	}
	if isRangeOperator(before.Operator) && before.Operator == after.Operator {
		if boundBroadened(before, after) {
			reasons = append(reasons, "numeric or time bounds were widened")
		}
	} else if valuesAreSuperset(before.Values, after.Values) {
		reasons = append(reasons, "filter values were expanded")
	} else if valuesChangedOutside(before.Values, after.Values) {
		reasons = append(reasons, "filter values changed beyond the previous set")
	}
	if before.Operator == domain.OpBetween && (after.Operator == domain.OpGTE || after.Operator == domain.OpLTE) {
		reasons = append(reasons, "a bounded range became one-sided")
	}
	if before.Operator == domain.OpLTE && after.Operator == domain.OpGTE {
		reasons = append(reasons, "the time direction changed")
	}
	return uniqueStrings(reasons)
}

func isWeakerOperator(before, after domain.Operator) bool {
	if before == after {
		return false
	}
	rank := map[domain.Operator]int{
		domain.OpEquals:   4,
		domain.OpBetween:  3,
		domain.OpIn:       2,
		domain.OpGTE:      1,
		domain.OpLTE:      1,
		domain.OpPrefix:   1,
		domain.OpContains: 0,
		domain.OpExists:   -1,
	}
	beforeRank, beforeOK := rank[before]
	afterRank, afterOK := rank[after]
	return beforeOK && afterOK && afterRank < beforeRank
}

func isRangeOperator(operator domain.Operator) bool {
	return operator == domain.OpGTE || operator == domain.OpLTE || operator == domain.OpBetween
}

func valuesAreSuperset(before, after []string) bool {
	if len(after) <= len(before) {
		return false
	}
	beforeSet := stringSet(before)
	for _, value := range after {
		if !beforeSet[value] {
			return true
		}
	}
	return false
}

func valuesChangedOutside(before, after []string) bool {
	afterSet := stringSet(after)
	beforeSet := stringSet(before)
	if len(afterSet) == len(beforeSet) && len(afterSet) == 0 {
		return false
	}
	for value := range afterSet {
		if !beforeSet[value] {
			return true
		}
	}
	return false
}

func stringSet(values []string) map[string]bool {
	result := make(map[string]bool, len(values))
	for _, value := range values {
		result[value] = true
	}
	return result
}

func boundBroadened(before, after domain.Condition) bool {
	switch before.Field {
	case "amount":
		left, err := strconv.ParseFloat(before.Values[0], 64)
		if err != nil {
			return false
		}
		right, err := strconv.ParseFloat(after.Values[0], 64)
		if err != nil {
			return false
		}
		if before.Operator == domain.OpGTE {
			return right < left
		}
		if before.Operator == domain.OpLTE {
			return right > left
		}
		leftUpper, err := strconv.ParseFloat(before.Values[1], 64)
		if err != nil {
			return false
		}
		rightUpper, err := strconv.ParseFloat(after.Values[1], 64)
		if err != nil {
			return false
		}
		return right < left || rightUpper > leftUpper
	case "created_at":
		left, err := parseBound(before.Values[0], false)
		if err != nil {
			return false
		}
		right, err := parseBound(after.Values[0], false)
		if err != nil {
			return false
		}
		if before.Operator == domain.OpGTE {
			return right.Before(left)
		}
		if before.Operator == domain.OpLTE {
			return right.After(left)
		}
		leftUpper, err := parseBound(before.Values[1], true)
		if err != nil {
			return false
		}
		rightUpper, err := parseBound(after.Values[1], true)
		if err != nil {
			return false
		}
		return right.Before(left) || rightUpper.After(leftUpper)
	}
	return false
}

func sameCondition(left, right domain.Condition) bool {
	if left.Field != right.Field || left.Operator != right.Operator || len(left.Values) != len(right.Values) {
		return false
	}
	return ConditionFingerprint(left) == ConditionFingerprint(right)
}

func cloneCondition(condition domain.Condition) *domain.Condition {
	condition.Values = append([]string(nil), condition.Values...)
	return &condition
}

func DeduplicateBroad(broad []domain.BroadCondition) []domain.BroadCondition {
	seen := make(map[string]bool, len(broad))
	result := make([]domain.BroadCondition, 0, len(broad))
	for _, item := range broad {
		if seen[item.Fingerprint] {
			continue
		}
		seen[item.Fingerprint] = true
		result = append(result, item)
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Field != result[j].Field {
			return result[i].Field < result[j].Field
		}
		return result[i].FilterID < result[j].FilterID
	})
	return result
}

func AllBroadConfirmed(broad []domain.BroadCondition, confirmations []domain.Confirmation) bool {
	return len(MissingConfirmations(broad, confirmations)) == 0
}

func MissingConfirmations(broad []domain.BroadCondition, confirmations []domain.Confirmation) []string {
	confirmed := make(map[string]bool, len(confirmations))
	for _, item := range confirmations {
		confirmed[item.Fingerprint] = true
	}
	missing := make([]string, 0)
	for _, item := range broad {
		if !confirmed[item.Fingerprint] {
			missing = append(missing, item.Fingerprint)
		}
	}
	return uniqueStrings(missing)
}

func uniqueStrings(values []string) []string {
	seen := make(map[string]bool, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		if !seen[value] {
			seen[value] = true
			result = append(result, value)
		}
	}
	return result
}
