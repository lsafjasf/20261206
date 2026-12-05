package main

import "time"

type Model struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
}

type IdentityRecord struct {
	ModelID string `json:"modelId"`
	Name    string `json:"name"`
	Note    string `json:"note,omitempty"`
}

type Source struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	URL   string `json:"url"`
}

type Claim struct {
	Text    string `json:"text"`
	Correct bool   `json:"correct"`
}

type Answer struct {
	ID        string   `json:"id"`
	ModelID   string   `json:"modelId"`
	Text      string   `json:"text"`
	Claims    []Claim  `json:"claims,omitempty"`
	SourceIDs []string `json:"sourceIds,omitempty"`
}

type Pair struct {
	ID        string   `json:"id"`
	Question  string   `json:"question"`
	JudgeID   string   `json:"judgeId"`
	A         Answer   `json:"a"`
	B         Answer   `json:"b"`
	BiasFlags []string `json:"biasFlags,omitempty"`
}

type PreferenceReason struct {
	ID             string             `json:"id"`
	PairID         string             `json:"pairId"`
	Direction      string             `json:"direction"`
	JudgeID        string             `json:"judgeId"`
	LeaseID        string             `json:"leaseId"`
	Verdict        string             `json:"verdict"`
	WinnerAnswerID string             `json:"winnerAnswerId,omitempty"`
	Scores         map[string]float64 `json:"scores"`
	Rationale      string             `json:"rationale"`
}

type ConsistencyRecord struct {
	PairID                   string   `json:"pairId"`
	JudgeID                  string   `json:"judgeId"`
	Status                   string   `json:"status"`
	StableAnswerID           string   `json:"stableAnswerId,omitempty"`
	AveragePreferredAnswerID string   `json:"averagePreferredAnswerId,omitempty"`
	ReviewRequired           bool     `json:"reviewRequired"`
	ReviewCodes              []string `json:"reviewCodes,omitempty"`
	BiasFlags                []string `json:"biasFlags,omitempty"`
	Note                     string   `json:"note,omitempty"`
}

type ManualReview struct {
	ID     string   `json:"id"`
	PairID string   `json:"pairId"`
	Kind   string   `json:"kind"`
	Codes  []string `json:"codes,omitempty"`
	Reason string   `json:"reason"`
	Status string   `json:"status"`
}

type Lease struct {
	ID         string    `json:"id"`
	Resource   string    `json:"resource"`
	Holder     string    `json:"holder"`
	AcquiredAt time.Time `json:"acquiredAt"`
	ExpiresAt  time.Time `json:"expiresAt"`
	Released   bool      `json:"released"`
}
