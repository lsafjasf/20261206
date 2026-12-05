package model

import "time"

type Rule struct {
	ID           string        `json:"id"`
	Version      int           `json:"version"`
	Description  string        `json:"description"`
	Tools        []string      `json:"tools,omitempty"`
	Capabilities []string      `json:"capabilities,omitempty"`
	StepIDs      []string      `json:"stepIds,omitempty"`
	ParamPolicy  ParamPolicy   `json:"paramPolicy"`
	ToolPolicy   ToolPolicy    `json:"toolPolicy"`
	Advisory     bool          `json:"advisory,omitempty"`
	UpdatedAt    time.Time     `json:"updatedAt"`
	UpdatedBy    string        `json:"updatedBy"`
	History      []RuleVersion `json:"history,omitempty"`
}

type RuleVersion struct {
	Version      int         `json:"version"`
	Description  string      `json:"description"`
	Tools        []string    `json:"tools,omitempty"`
	Capabilities []string    `json:"capabilities,omitempty"`
	StepIDs      []string    `json:"stepIds,omitempty"`
	ParamPolicy  ParamPolicy `json:"paramPolicy"`
	ToolPolicy   ToolPolicy  `json:"toolPolicy"`
	Advisory     bool        `json:"advisory,omitempty"`
	UpdatedAt    time.Time   `json:"updatedAt"`
	UpdatedBy    string      `json:"updatedBy"`
	Reason       string      `json:"reason,omitempty"`
}

type RulePatch struct {
	Description  *string      `json:"description,omitempty"`
	Tools        *[]string    `json:"tools,omitempty"`
	Capabilities *[]string    `json:"capabilities,omitempty"`
	StepIDs      *[]string    `json:"stepIds,omitempty"`
	ParamPolicy  *ParamPolicy `json:"paramPolicy,omitempty"`
	ToolPolicy   *ToolPolicy  `json:"toolPolicy,omitempty"`
	Advisory     *bool        `json:"advisory,omitempty"`
	Reason       string       `json:"reason,omitempty"`
	Operator     string       `json:"operator,omitempty"`
}
