package filter

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"retrievalplan/internal/domain"
)

func Evaluate(record domain.Record, conditions []domain.Condition) (bool, []domain.RecordFailure) {
	var failures []domain.RecordFailure
	for _, condition := range conditions {
		matched, reason := evaluateOne(record, condition)
		if reason != "" {
			failures = append(failures, domain.RecordFailure{
				RecordID: record.ID,
				FilterID: condition.ID,
				Field:    condition.Field,
				Reason:   reason,
			})
			continue
		}
		if !matched {
			return false, failures
		}
	}
	return len(failures) == 0, failures
}

func evaluateOne(record domain.Record, condition domain.Condition) (bool, string) {
	if recordHasDefect(record, condition.Field) {
		return false, fmt.Sprintf("record field %s is malformed", condition.Field)
	}
	switch condition.Field {
	case "id":
		return matchText(record.ID, condition)
	case "tenant":
		return matchText(record.Tenant, condition)
	case "department":
		return matchText(record.Department, condition)
	case "region":
		return matchText(record.Region, condition)
	case "classification":
		return matchText(record.Classification, condition)
	case "status":
		return matchText(record.Status, condition)
	case "owner":
		return matchText(record.Owner, condition)
	case "channel":
		return matchText(record.Channel, condition)
	case "summary":
		return matchText(record.Summary, condition)
	case "tags":
		return matchTags(record.Tags, condition)
	case "amount":
		return matchNumber(record.Amount, condition)
	case "created_at":
		return matchTime(record.CreatedAt, condition)
	default:
		return false, "unsupported field"
	}
}

func recordHasDefect(record domain.Record, field string) bool {
	for _, defect := range record.Defects {
		if defect == field {
			return true
		}
	}
	return false
}

func matchText(actual string, condition domain.Condition) (bool, string) {
	actual = strings.ToLower(actual)
	switch condition.Operator {
	case domain.OpEquals, domain.OpIn, domain.OpBetween:
		for _, value := range condition.Values {
			if actual == strings.ToLower(value) {
				return true, ""
			}
		}
		return false, ""
	case domain.OpContains:
		for _, value := range condition.Values {
			if strings.Contains(actual, strings.ToLower(value)) {
				return true, ""
			}
		}
		return false, ""
	case domain.OpPrefix:
		for _, value := range condition.Values {
			if strings.HasPrefix(actual, strings.ToLower(value)) {
				return true, ""
			}
		}
		return false, ""
	case domain.OpExists:
		return actual != "", ""
	default:
		return false, fmt.Sprintf("operator %s is not valid for text field %s", condition.Operator, condition.Field)
	}
}

func matchTags(tags []string, condition domain.Condition) (bool, string) {
	joined := strings.ToLower(strings.Join(tags, " "))
	switch condition.Operator {
	case domain.OpEquals, domain.OpIn:
		for _, tag := range tags {
			for _, value := range condition.Values {
				if strings.EqualFold(tag, value) {
					return true, ""
				}
			}
		}
		return false, ""
	case domain.OpContains, domain.OpPrefix:
		for _, value := range condition.Values {
			value = strings.ToLower(value)
			if condition.Operator == domain.OpPrefix {
				for _, tag := range tags {
					if strings.HasPrefix(strings.ToLower(tag), value) {
						return true, ""
					}
				}
				continue
			}
			if strings.Contains(joined, value) {
				return true, ""
			}
		}
		return false, ""
	case domain.OpExists:
		return len(tags) > 0, ""
	default:
		return false, fmt.Sprintf("operator %s is not valid for tags", condition.Operator)
	}
}

func matchNumber(actual any, condition domain.Condition) (bool, string) {
	value, err := numberValue(actual)
	if err != nil {
		return false, err.Error()
	}
	switch condition.Operator {
	case domain.OpEquals, domain.OpIn:
		for _, raw := range condition.Values {
			target, err := strconv.ParseFloat(raw, 64)
			if err != nil {
				return false, fmt.Sprintf("invalid numeric filter value %q", raw)
			}
			if value == target {
				return true, ""
			}
		}
		return false, ""
	case domain.OpGTE, domain.OpLTE, domain.OpBetween:
		return matchNumericBounds(value, condition)
	case domain.OpExists:
		return true, ""
	default:
		return false, fmt.Sprintf("operator %s is not valid for amount", condition.Operator)
	}
}

func matchNumericBounds(value float64, condition domain.Condition) (bool, string) {
	lower, err := strconv.ParseFloat(condition.Values[0], 64)
	if err != nil {
		return false, fmt.Sprintf("invalid numeric filter value %q", condition.Values[0])
	}
	if condition.Operator == domain.OpGTE {
		return value >= lower, ""
	}
	if condition.Operator == domain.OpLTE {
		return value <= lower, ""
	}
	upper, err := strconv.ParseFloat(condition.Values[1], 64)
	if err != nil {
		return false, fmt.Sprintf("invalid numeric filter value %q", condition.Values[1])
	}
	return value >= lower && value <= upper, ""
}

func matchTime(actual time.Time, condition domain.Condition) (bool, string) {
	switch condition.Operator {
	case domain.OpGTE, domain.OpLTE, domain.OpBetween:
		lower, err := parseBound(condition.Values[0], false)
		if err != nil {
			return false, fmt.Sprintf("invalid time filter value %q", condition.Values[0])
		}
		if condition.Operator == domain.OpGTE {
			return !actual.Before(lower), ""
		}
		if condition.Operator == domain.OpLTE {
			upper, err := parseBound(condition.Values[0], true)
			if err != nil {
				return false, fmt.Sprintf("invalid time filter value %q", condition.Values[0])
			}
			return !actual.After(upper), ""
		}
		upper, err := parseBound(condition.Values[1], true)
		if err != nil {
			return false, fmt.Sprintf("invalid time filter value %q", condition.Values[1])
		}
		return !actual.Before(lower) && !actual.After(upper), ""
	case domain.OpEquals, domain.OpIn:
		for _, raw := range condition.Values {
			bound, err := parseBound(raw, false)
			if err != nil {
				continue
			}
			if actual.Equal(bound) {
				return true, ""
			}
		}
		return false, ""
	case domain.OpExists:
		return !actual.IsZero(), ""
	default:
		return false, fmt.Sprintf("operator %s is not valid for created_at", condition.Operator)
	}
}

func parseBound(raw string, endOfDay bool) (time.Time, error) {
	if parsed, err := time.Parse(time.RFC3339, raw); err == nil {
		return parsed, nil
	}
	parsed, err := time.Parse("2006-01-02", raw)
	if err != nil {
		return time.Time{}, err
	}
	if endOfDay {
		return parsed.Add(24*time.Hour - time.Nanosecond), nil
	}
	return parsed, nil
}

func numberValue(value any) (float64, error) {
	switch typed := value.(type) {
	case float64:
		return typed, nil
	case float32:
		return float64(typed), nil
	case int:
		return float64(typed), nil
	case int64:
		return float64(typed), nil
	case string:
		parsed, err := strconv.ParseFloat(typed, 64)
		if err != nil {
			return 0, fmt.Errorf("record amount is malformed")
		}
		return parsed, nil
	default:
		return 0, fmt.Errorf("record amount has unsupported type")
	}
}
