package filter

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"retrievalplan/internal/domain"
)

var fieldAliases = map[string]string{
	"id":             "id",
	"tenant":         "tenant",
	"tenant_id":      "tenant",
	"tenantid":       "tenant",
	"department":     "department",
	"department_id":  "department",
	"dept":           "department",
	"region":         "region",
	"classification": "classification",
	"data_class":     "classification",
	"status":         "status",
	"owner":          "owner",
	"owner_id":       "owner",
	"created_at":     "created_at",
	"createdat":      "created_at",
	"created":        "created_at",
	"amount":         "amount",
	"tags":           "tags",
	"tag":            "tags",
	"channel":        "channel",
	"summary":        "summary",
}

var knownFields = map[string]bool{
	"id": true, "tenant": true, "department": true, "region": true,
	"classification": true, "status": true, "owner": true,
	"created_at": true, "amount": true, "tags": true, "channel": true,
	"summary": true,
}

var operatorAliases = map[string]domain.Operator{
	"eq":         domain.OpEquals,
	"=":          domain.OpEquals,
	"equals":     domain.OpEquals,
	"equal":      domain.OpEquals,
	"in":         domain.OpIn,
	"one_of":     domain.OpIn,
	"contains":   domain.OpContains,
	"substring":  domain.OpContains,
	"prefix":     domain.OpPrefix,
	"startswith": domain.OpPrefix,
	"gte":        domain.OpGTE,
	">=":         domain.OpGTE,
	"since":      domain.OpGTE,
	"lte":        domain.OpLTE,
	"<=":         domain.OpLTE,
	"until":      domain.OpLTE,
	"between":    domain.OpBetween,
	"exists":     domain.OpExists,
	"any":        domain.OpExists,
}

func Normalize(conditions []domain.Condition) ([]domain.Condition, error) {
	if len(conditions) == 0 {
		return nil, fmt.Errorf("at least one filter is required")
	}
	normalized := make([]domain.Condition, 0, len(conditions))
	usedIDs := make(map[string]int, len(conditions))
	for i, input := range conditions {
		condition, err := normalizeOne(input, i)
		if err != nil {
			return nil, err
		}
		baseID := condition.ID
		usedIDs[baseID]++
		if usedIDs[baseID] > 1 {
			condition.ID = fmt.Sprintf("%s-%d", baseID, usedIDs[baseID])
		}
		normalized = append(normalized, condition)
	}
	return normalized, nil
}

func normalizeOne(input domain.Condition, index int) (domain.Condition, error) {
	var out domain.Condition
	out.ID = strings.TrimSpace(input.ID)
	out.Field = strings.ToLower(strings.TrimSpace(input.Field))
	if alias, ok := fieldAliases[out.Field]; ok {
		out.Field = alias
	}
	if !knownFields[out.Field] {
		return out, fmt.Errorf("filters[%d]: unsupported field %q", index, input.Field)
	}
	opText := strings.ToLower(strings.TrimSpace(string(input.Operator)))
	op, ok := operatorAliases[opText]
	if !ok {
		return out, fmt.Errorf("filters[%d]: unsupported operator %q", index, input.Operator)
	}
	out.Operator = op
	out.Broad = input.Broad
	out.Note = strings.TrimSpace(input.Note)
	out.Values = cleanValues(input.Values)
	switch op {
	case domain.OpGTE, domain.OpLTE, domain.OpBetween:
		if out.Field != "created_at" && out.Field != "amount" {
			return out, fmt.Errorf("filters[%d]: operator %s requires created_at or amount", index, op)
		}
	case domain.OpContains, domain.OpPrefix:
		if out.Field == "created_at" || out.Field == "amount" {
			return out, fmt.Errorf("filters[%d]: operator %s does not support numeric or time fields", index, op)
		}
	}
	if len(out.Values) == 0 && op != domain.OpExists {
		return out, fmt.Errorf("filters[%d]: values are required for %s", index, op)
	}
	if op == domain.OpBetween && len(out.Values) != 2 {
		return out, fmt.Errorf("filters[%d]: between requires exactly two values", index)
	}
	if out.ID == "" {
		out.ID = out.Field + "-" + string(op)
	}
	return out, nil
}

func cleanValues(values []string) []string {
	seen := make(map[string]bool, len(values))
	cleaned := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		cleaned = append(cleaned, value)
	}
	return cleaned
}

func FilterHash(conditions []domain.Condition) string {
	type canonicalCondition struct {
		Field    string   `json:"field"`
		Operator string   `json:"operator"`
		Values   []string `json:"values,omitempty"`
	}
	canonical := make([]canonicalCondition, 0, len(conditions))
	for _, condition := range conditions {
		values := append([]string(nil), condition.Values...)
		sort.Strings(values)
		canonical = append(canonical, canonicalCondition{
			Field:    condition.Field,
			Operator: string(condition.Operator),
			Values:   values,
		})
	}
	sort.Slice(canonical, func(i, j int) bool {
		left := canonical[i].Field + "\x00" + canonical[i].Operator + "\x00" + strings.Join(canonical[i].Values, "\x00")
		right := canonical[j].Field + "\x00" + canonical[j].Operator + "\x00" + strings.Join(canonical[j].Values, "\x00")
		return left < right
	})
	data, _ := json.Marshal(canonical)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func ConditionFingerprint(condition domain.Condition) string {
	values := append([]string(nil), condition.Values...)
	sort.Strings(values)
	data, _ := json.Marshal(struct {
		Field    string   `json:"field"`
		Operator string   `json:"operator"`
		Values   []string `json:"values,omitempty"`
	}{condition.Field, string(condition.Operator), values})
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
