package model

import "time"

type Resolution struct {
	At       time.Time       `json:"at"`
	Operator string          `json:"operator"`
	Status   ObjectiveStatus `json:"status"`
	Note     string          `json:"note,omitempty"`
}

type Objection struct {
	ID          string          `json:"id"`
	RunNo       int             `json:"runNo"`
	StepID      string          `json:"stepId"`
	ReceiptID   string          `json:"receiptId,omitempty"`
	Author      string          `json:"author"`
	Reason      string          `json:"reason"`
	Status      ObjectiveStatus `json:"status"`
	CreatedAt   time.Time       `json:"createdAt"`
	Resolutions []Resolution    `json:"resolutions,omitempty"`
}
