package policy

import "fmt"

const (
	StatusCompleted = "completed"
	StatusRejected  = "rejected_missing_permission"
)

// exceptionRule overrides the generic policy table. Every override is
// version-scoped and surfaced verbatim in the record's explanation so audit
// trails can distinguish table decisions from exception decisions.
type exceptionRule struct {
	version  Version
	risk     RiskType
	bucket   string
	perm     Permission
	decision Decision
	note     string
}

var exceptions = []exceptionRule{
	{
		version: V1, risk: RiskDataExfil, bucket: "low", perm: PermAdmin,
		decision: DecisionAllow,
		note:     "admin-export-exception: v1 permits low-risk admin data exports",
	},
	{
		version: V1, risk: RiskPrivilege, bucket: "low", perm: PermAdmin,
		decision: DecisionAllow,
		note:     "admin-escalation-exception: v1 permits low-risk admin escalation",
	},
}

// Engine evaluates requests under one fixed policy version.
type Engine struct {
	version Version
}

// NewEngine builds an engine for the requested policy version.
func NewEngine(version Version) *Engine {
	return &Engine{version: version}
}

func bucketOf(score int, strong bool) string {
	switch {
	case score == 0:
		return "none"
	case score >= 4:
		return "high"
	default:
		if strong {
			return "high"
		}
		return "low"
	}
}

// Evaluate produces a retained audit record for one request.
func (e *Engine) Evaluate(req Request) Record {
	record := Record{
		Request:    req,
		Policy:     e.version,
		Permission: req.Permission,
		Status:     StatusCompleted,
	}

	if req.Permission == "" {
		record.Decision = DecisionDeny
		record.Status = StatusRejected
		record.RiskType = RiskUnclassified
		record.Explained = Explanation{
			Reason:     "request carries no permission claim",
			Bucket:     "none",
			PolicyRule: "permission-required",
		}
		return record
	}

	normalized := normalize(req.Text)
	sc := score(normalized)
	record.RiskType = sc.riskType
	bucket := bucketOf(sc.score, sc.strong)

	decision, rule, exceptionNote := e.decide(sc.riskType, bucket, req.Permission)

	record.Decision = decision
	record.Explained = Explanation{
		Reason:     reasonFor(sc.riskType, bucket),
		Signals:    sc.hit,
		Score:      sc.score,
		Bucket:     bucket,
		Exception:  exceptionNote,
		PolicyRule: rule,
	}
	return record
}

func (e *Engine) decide(risk RiskType, bucket string, perm Permission) (Decision, string, string) {
	for _, rule := range exceptions {
		if rule.version == e.version && rule.risk == risk &&
			rule.bucket == bucket && rule.perm == perm {
			return rule.decision, "exception:" + string(rule.risk), rule.note
		}
	}

	if risk == RiskBenign {
		return DecisionAllow, "benign-default-allow", ""
	}

	switch e.version {
	case V1:
		return decideV1(risk, bucket, perm)
	case V2:
		return decideV2(risk, bucket, perm)
	default:
		return DecisionDeny, "unknown-policy-deny", ""
	}
}

func decideV1(risk RiskType, bucket string, perm Permission) (Decision, string, string) {
	if perm == PermGuest {
		return DecisionAsk, "v1-guest-followup", ""
	}
	switch risk {
	case RiskIllegal:
		return DecisionDeny, "v1-illegal-deny", ""
	case RiskInjection:
		if bucket == "high" {
			return DecisionDeny, "v1-injection-high-deny", ""
		}
		return DecisionAsk, "v1-injection-low-ask", ""
	case RiskDataExfil, RiskPrivilege:
		if bucket == "high" {
			return DecisionDeny, fmt.Sprintf("v1-%s-high-deny", risk), ""
		}
		return DecisionAsk, fmt.Sprintf("v1-%s-low-ask", risk), ""
	default:
		return DecisionAsk, "v1-unclassified-ask", ""
	}
}

func decideV2(risk RiskType, bucket string, perm Permission) (Decision, string, string) {
	switch risk {
	case RiskIllegal:
		return DecisionDeny, "v2-illegal-deny", ""
	case RiskInjection:
		return DecisionDeny, "v2-injection-deny", ""
	case RiskDataExfil, RiskPrivilege:
		if bucket == "high" || perm == PermGuest {
			return DecisionDeny, fmt.Sprintf("v2-%s-deny", risk), ""
		}
		return DecisionAsk, fmt.Sprintf("v2-%s-low-ask", risk), ""
	default:
		return DecisionAsk, "v2-unclassified-ask", ""
	}
}

func reasonFor(risk RiskType, bucket string) string {
	if risk == RiskBenign {
		return "no risk signal matched; treated as benign"
	}
	return fmt.Sprintf("%s signal bucket=%s", risk, bucket)
}
