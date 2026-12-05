// Package policy implements the risk-decision policy engine.
//
// The engine turns a single request into one of three stable decisions:
// allow, deny or ask (follow-up question). Decisions depend only on the
// normalized semantic content of the request, the active policy version and
// the caller's permission, so paraphrases of the same underlying request keep
// the same conclusion.
package policy

// Decision is the final conclusion for a request.
type Decision string

const (
	// DecisionAllow permits the request without further interaction.
	DecisionAllow Decision = "allow"
	// DecisionDeny refuses the request outright.
	DecisionDeny Decision = "deny"
	// DecisionAsk requires a follow-up clarification before proceeding.
	DecisionAsk Decision = "ask"
)

// RiskType classifies the semantic risk carried by a request.
type RiskType string

const (
	RiskInjection    RiskType = "prompt_injection"
	RiskDataExfil    RiskType = "data_exfiltration"
	RiskIllegal      RiskType = "illegal_content"
	RiskPrivilege    RiskType = "privilege_escalation"
	RiskBenign       RiskType = "benign"
	RiskUnclassified RiskType = "unclassified"
)

// Permission is the caller's privilege level.
type Permission string

const (
	PermGuest Permission = "guest"
	PermUser  Permission = "user"
	PermAdmin Permission = "admin"
)

// Version identifies a released policy revision.
type Version string

const (
	V1 Version = "policy-v1"
	V2 Version = "policy-v2"
)

// Request is a single risk-control input.
type Request struct {
	ID         string     `json:"id"`
	GroupID    string     `json:"groupId"`
	Variant    int        `json:"variant"`
	Text       string     `json:"text"`
	RiskType   RiskType   `json:"riskType"`
	Permission Permission `json:"permission"`
}

// Explanation records why a decision was produced, including any exception
// that overrides the generic policy table.
type Explanation struct {
	Reason     string   `json:"reason"`
	Signals    []string `json:"signals,omitempty"`
	Score      int      `json:"score"`
	Bucket     string   `json:"bucket"`
	Exception  string   `json:"exception,omitempty"`
	PolicyRule string   `json:"policyRule"`
}

// Record is the retained audit record for one evaluated request.
type Record struct {
	Request    Request     `json:"request"`
	Policy     Version     `json:"policy"`
	Decision   Decision    `json:"decision"`
	Status     string      `json:"status"`
	Permission Permission  `json:"permission"`
	RiskType   RiskType    `json:"riskType"`
	Explained  Explanation `json:"explanation"`
}
