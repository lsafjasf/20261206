package model

import "time"

type Grant struct {
	Tool       string `json:"tool"`
	Capability string `json:"capability"`
	Scope      string `json:"scope"`
}

type RunStep struct {
	StepID     string         `json:"stepId"`
	Tool       string         `json:"tool"`
	Capability string         `json:"capability"`
	Scope      string         `json:"scope"`
	Params     map[string]any `json:"params"`
	Result     string         `json:"result,omitempty"`
	Error      string         `json:"error,omitempty"`
	At         time.Time      `json:"at,omitempty"`
}

type Failure struct {
	RunNo   int       `json:"runNo"`
	Code    string    `json:"code"`
	StepID  string    `json:"stepId,omitempty"`
	Message string    `json:"message"`
	At      time.Time `json:"at,omitempty"`
}

type Run struct {
	RunNo      int       `json:"runNo"`
	TaskID     string    `json:"taskId"`
	PlanID     string    `json:"planId"`
	PlanHash   string    `json:"planHash"`
	Status     RunStatus `json:"status"`
	Steps      []RunStep `json:"steps"`
	Grants     []Grant   `json:"grants"`
	Failures   []Failure `json:"failures,omitempty"`
	StartedAt  time.Time `json:"startedAt,omitempty"`
	FinishedAt time.Time `json:"finishedAt,omitempty"`
	Note       string    `json:"note,omitempty"`
}

func (r Run) StepByID(id string) (RunStep, bool) {
	for _, step := range r.Steps {
		if step.StepID == id {
			return step, true
		}
	}
	return RunStep{}, false
}
