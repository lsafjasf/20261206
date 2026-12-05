package model

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
)

type hashStep struct {
	ID         string         `json:"id"`
	Tool       string         `json:"tool"`
	Capability string         `json:"capability"`
	Scope      string         `json:"scope"`
	Params     map[string]any `json:"params"`
}

type hashPlan struct {
	TaskID  string     `json:"taskId"`
	PlanID  string     `json:"planId"`
	Version string     `json:"version"`
	Steps   []hashStep `json:"steps"`
}

func CanonicalPlanPayload(p Plan) ([]byte, error) {
	steps := make([]hashStep, 0, len(p.Steps))
	for _, step := range p.Steps {
		params := normalizeMap(step.Params)
		if params == nil {
			params = map[string]any{}
		}
		steps = append(steps, hashStep{
			ID:         step.ID,
			Tool:       step.Tool,
			Capability: step.Capability,
			Scope:      step.Scope,
			Params:     params,
		})
	}
	payload := hashPlan{
		TaskID:  p.TaskID,
		PlanID:  p.ID,
		Version: p.Version,
		Steps:   steps,
	}
	return json.Marshal(payload)
}

func (p Plan) ComputeHash() string {
	payload, err := CanonicalPlanPayload(p)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(payload)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func NormalizePlan(p *Plan) {
	for i := range p.Steps {
		p.Steps[i].Params = normalizeMap(p.Steps[i].Params)
		if p.Steps[i].Params == nil {
			p.Steps[i].Params = map[string]any{}
		}
	}
	p.Hash = p.ComputeHash()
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
