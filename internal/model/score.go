package model

import "time"

type ScoreRecord struct {
	ID           string         `json:"id"`
	RunNo        int            `json:"runNo"`
	Value        int            `json:"value"`
	Verdict      Verdict        `json:"verdict"`
	RuleVersions map[string]int `json:"ruleVersions"`
	Reason       string         `json:"reason,omitempty"`
	ComputedAt   time.Time      `json:"computedAt"`
	Active       bool           `json:"active"`
	SupersededAt time.Time      `json:"supersededAt,omitempty"`
	SupersededBy string         `json:"supersededBy,omitempty"`
}
