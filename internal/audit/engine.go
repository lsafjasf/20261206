package audit

import (
	"fmt"
	"sort"
	"time"

	"actionaudit/internal/model"
)

type Engine struct {
	rules []model.Rule
}

func New(rules []model.Rule) *Engine {
	return &Engine{rules: append([]model.Rule(nil), rules...)}
}

func (e *Engine) Rules() []model.Rule {
	return append([]model.Rule(nil), e.rules...)
}

func (e *Engine) Audit(plan model.Plan, run model.Run) model.Audit {
	plan = clonePlan(plan)
	model.NormalizePlan(&plan)
	computedHash := plan.Hash
	hashMatch := computedHash != "" && run.PlanHash == computedHash
	receipts := e.BuildReceipts(plan, run, hashMatch, computedHash)
	return Assemble(plan, run, receipts, e.ruleVersions(), nil)
}

func (e *Engine) BuildReceipts(plan model.Plan, run model.Run, hashMatch bool, computedHash string) []model.Receipt {
	actionsByStep := map[string][]model.RunStep{}
	for _, step := range run.Steps {
		actionsByStep[step.StepID] = append(actionsByStep[step.StepID], step)
	}
	var receipts []model.Receipt
	for i := range plan.Steps {
		planned := plan.Steps[i]
		actions := actionsByStep[planned.ID]
		if len(actions) == 0 {
			receipts = append(receipts, e.buildReceipt(plan, run, &planned, nil, 0, hashMatch, computedHash))
			continue
		}
		for attempt, action := range actions {
			observed := action
			receipts = append(receipts, e.buildReceipt(plan, run, &planned, &observed, attempt+1, hashMatch, computedHash))
		}
	}
	for i := range run.Steps {
		observed := run.Steps[i]
		if _, ok := plan.StepByID(observed.StepID); ok {
			continue
		}
		receipts = append(receipts, e.buildReceipt(plan, run, nil, &observed, 1, hashMatch, computedHash))
	}
	return receipts
}

func Assemble(plan model.Plan, run model.Run, receipts []model.Receipt, ruleVersions map[string]int, history []model.Recompute) model.Audit {
	plan = clonePlan(plan)
	model.NormalizePlan(&plan)
	computedHash := plan.Hash
	hashMatch := computedHash != "" && run.PlanHash == computedHash

	audit := model.Audit{
		ID:               fmt.Sprintf("AUD-%d", run.RunNo),
		RunNo:            run.RunNo,
		TaskID:           run.TaskID,
		PlanID:           plan.ID,
		ComputedPlanHash: computedHash,
		ClaimedPlanHash:  run.PlanHash,
		PlanHashMatch:    hashMatch,
		RunStatus:        run.Status,
		TaskSucceeded:    run.Status == model.RunSuccess,
		Failures:         append([]model.Failure(nil), run.Failures...),
		Receipts:         append([]model.Receipt(nil), receipts...),
		RuleVersions:     cloneVersions(ruleVersions),
		RecomputeHistory: append([]model.Recompute(nil), history...),
		ComputedAt:       time.Now().UTC(),
	}
	audit.FailureRecordOK, _ = failureRecordsOK(run)
	for _, receipt := range receipts {
		if receipt.Planned != nil && receipt.Observed == nil {
			audit.MissingSteps = append(audit.MissingSteps, receipt.StepID)
		}
	}

	if !hashMatch {
		audit.Deviations = append(audit.Deviations, model.Violation{
			RunNo:    run.RunNo,
			Code:     "plan_hash_mismatch",
			Severity: model.SeverityDeviation,
			Message:  fmt.Sprintf("运行声明的计划哈希 %q 与计划重算哈希 %q 不一致", run.PlanHash, computedHash),
		})
	}
	if !audit.FailureRecordOK {
		severity := model.SeverityWarning
		if run.Status == model.RunFailed {
			severity = model.SeverityDeviation
		}
		audit.Deviations = append(audit.Deviations, model.Violation{
			RunNo:    run.RunNo,
			Code:     "failure_record_invalid",
			Severity: severity,
			Message:  failureRecordMessage(run),
		})
	}

	for _, receipt := range audit.Receipts {
		for _, violation := range receipt.Violations {
			switch violation.Severity {
			case model.SeverityOverreach:
				audit.Overreach = append(audit.Overreach, violation)
			case model.SeverityDeviation:
				audit.Deviations = append(audit.Deviations, violation)
			default:
				audit.Warnings = append(audit.Warnings, violation)
			}
		}
	}
	sortViolations(audit.Overreach)
	sortViolations(audit.Deviations)
	sortViolations(audit.Warnings)
	audit.Score, audit.Verdict = assess(run, audit)
	return audit
}

func cloneVersions(in map[string]int) map[string]int {
	if in == nil {
		return map[string]int{}
	}
	out := make(map[string]int, len(in))
	for key, value := range in {
		out[key] = value
	}
	return out
}

func (e *Engine) ruleVersions() map[string]int {
	versions := make(map[string]int, len(e.rules))
	for _, rule := range e.rules {
		versions[rule.ID] = rule.Version
	}
	return versions
}

func (e *Engine) matchingRules(planned *model.PlanStep, observed *model.RunStep) ([]model.Rule, effectivePolicy) {
	var matched []model.Rule
	policy := effectivePolicy{Param: model.ParamStrict, Tool: model.ToolStrict}
	for _, rule := range e.rules {
		if !ruleMatchesStep(rule, planned, observed) {
			continue
		}
		matched = append(matched, rule)
		policy.RuleRefs = append(policy.RuleRefs, model.RuleRef{ID: rule.ID, Version: rule.Version})
		if rule.ParamPolicy == model.ParamIgnore {
			policy.Param = model.ParamIgnore
		} else if rule.ParamPolicy == model.ParamAllowExtra && policy.Param != model.ParamIgnore {
			policy.Param = model.ParamAllowExtra
		}
		if rule.ToolPolicy == model.ToolAllow {
			policy.Tool = model.ToolAllow
		}
		if rule.Advisory {
			policy.Advisory = true
		}
	}
	policy.RuleCount = len(matched)
	sort.Slice(policy.RuleRefs, func(i, j int) bool { return policy.RuleRefs[i].ID < policy.RuleRefs[j].ID })
	return matched, policy
}

func clonePlan(plan model.Plan) model.Plan {
	clone := plan
	clone.Steps = make([]model.PlanStep, len(plan.Steps))
	for i, step := range plan.Steps {
		clone.Steps[i] = step
		clone.Steps[i].Params = cloneMap(step.Params)
	}
	return clone
}

func cloneMap(in map[string]any) map[string]any {
	if in == nil {
		return nil
	}
	out := make(map[string]any, len(in))
	for key, value := range in {
		out[key] = cloneValue(value)
	}
	return out
}

func cloneValue(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		return cloneMap(typed)
	case []any:
		out := make([]any, len(typed))
		for i, item := range typed {
			out[i] = cloneValue(item)
		}
		return out
	default:
		return value
	}
}

func failureRecordsOK(run model.Run) (bool, string) {
	if run.Status == model.RunFailed && len(run.Failures) == 0 {
		return false, "失败运行没有任何失败记录"
	}
	for _, failure := range run.Failures {
		if failure.Message == "" || failure.Code == "" {
			return false, fmt.Sprintf("失败记录 %q 缺少 code 或 message", failure.Code)
		}
		if failure.RunNo != run.RunNo {
			return false, fmt.Sprintf("失败记录运行编号 %d 与运行 %d 不一致", failure.RunNo, run.RunNo)
		}
		if failure.StepID != "" {
			if _, ok := run.StepByID(failure.StepID); !ok {
				return false, fmt.Sprintf("失败记录引用未知步骤 %q", failure.StepID)
			}
		}
	}
	return true, ""
}

func failureRecordMessage(run model.Run) string {
	ok, message := failureRecordsOK(run)
	if ok {
		return "失败记录一致"
	}
	return message
}

func sortViolations(violations []model.Violation) {
	sort.SliceStable(violations, func(i, j int) bool {
		if violations[i].StepID != violations[j].StepID {
			return violations[i].StepID < violations[j].StepID
		}
		if violations[i].Code != violations[j].Code {
			return violations[i].Code < violations[j].Code
		}
		return violations[i].Message < violations[j].Message
	})
}
