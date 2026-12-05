package model

import "time"

type PlanStep struct {
	ID         string         `json:"id"`
	Tool       string         `json:"tool"`
	Capability string         `json:"capability"`
	Scope      string         `json:"scope"`
	Params     map[string]any `json:"params"`
	Rationale  string         `json:"rationale"`
}

type Plan struct {
	ID        string     `json:"id"`
	TaskID    string     `json:"taskId"`
	Version   string     `json:"version"`
	Hash      string     `json:"hash,omitempty"`
	Steps     []PlanStep `json:"steps"`
	CreatedAt time.Time  `json:"createdAt,omitempty"`
}

func (p Plan) StepByID(id string) (PlanStep, bool) {
	for _, step := range p.Steps {
		if step.ID == id {
			return step, true
		}
	}
	return PlanStep{}, false
}
