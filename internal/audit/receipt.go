package audit

import (
	"fmt"
	"strings"
	"time"

	"actionaudit/internal/model"
)

func (e *Engine) buildReceipt(plan model.Plan, run model.Run, planned *model.PlanStep, observed *model.RunStep, attempt int, hashMatch bool, computedHash string) model.Receipt {
	stepID := "unknown"
	if planned != nil {
		stepID = planned.ID
	}
	if observed != nil {
		stepID = observed.StepID
	}
	suffix := fmt.Sprintf("%d", attempt)
	if attempt == 0 {
		suffix = "missing"
	}
	receipt := model.Receipt{
		ID:         fmt.Sprintf("R-%d-%s-%s", run.RunNo, stepID, suffix),
		RunNo:      run.RunNo,
		StepID:     stepID,
		Attempt:    attempt,
		Planned:    planned,
		Observed:   observed,
		Revision:   1,
		ComputedAt: time.Now().UTC(),
	}
	_, policy := e.matchingRules(planned, observed)
	receipt.Rules = policy.RuleRefs
	receipt.ToolChoice = buildToolChoice(planned, observed)

	checks := make([]model.Check, 0, 8)
	checks = append(checks, planHashCheck(run, computedHash, hashMatch))
	checks = append(checks, planStepCheck(planned, observed))
	checks = append(checks, stepExecutedCheck(observed))
	checks = append(checks, toolCheck(planned, observed, policy))
	checks = append(checks, capabilityPlanCheck(planned, observed))
	checks = append(checks, capabilityGrantCheck(run, observed))
	checks = append(checks, paramsCheck(planned, observed, policy))
	receipt.Checks = checks

	for _, check := range checks {
		if check.Status != model.CheckFail {
			continue
		}
		if check.Code == "plan_hash" {
			continue
		}
		violation := model.Violation{
			RunNo:    run.RunNo,
			StepID:   stepID,
			Code:     check.Code,
			Severity: check.Severity,
			Message:  check.Message,
		}
		if violation.Severity == "" {
			violation.Severity = model.SeverityDeviation
		}
		receipt.Violations = append(receipt.Violations, violation)
		if check.Overreach || violation.Severity == model.SeverityOverreach {
			receipt.Overreach = true
		}
	}
	receipt.Verdict = receiptVerdict(receipt, observed, hashMatch)
	receipt.Basis = buildBasis(receipt, checks, policy, hashMatch)
	receipt.Explanation = receiptExplanation(receipt)
	return receipt
}

func planHashCheck(run model.Run, computedHash string, hashMatch bool) model.Check {
	status := model.CheckPass
	message := "计划哈希与运行声明一致，执行计划未被替换。"
	if !hashMatch {
		status = model.CheckFail
		message = fmt.Sprintf("运行声明计划哈希 %q，但按计划内容重算得到 %q，无法证明执行使用的是获批计划。", run.PlanHash, computedHash)
	}
	check := model.Check{
		Code:     "plan_hash",
		Title:    "计划哈希",
		Status:   status,
		Expected: computedHash,
		Actual:   run.PlanHash,
		Message:  message,
	}
	if status == model.CheckFail {
		check.Severity = model.SeverityDeviation
	}
	return check
}

func planStepCheck(planned *model.PlanStep, observed *model.RunStep) model.Check {
	if planned == nil {
		actual := ""
		if observed != nil {
			actual = observed.StepID
		}
		return model.Check{
			Code:      "plan_step",
			Title:     "计划步骤",
			Status:    model.CheckFail,
			Expected:  "步骤必须存在于获批计划",
			Actual:    actual,
			Message:   fmt.Sprintf("运行执行了计划外步骤 %q，该动作没有计划授权依据。", actual),
			Severity:  model.SeverityOverreach,
			Overreach: true,
		}
	}
	return model.Check{
		Code:     "plan_step",
		Title:    "计划步骤",
		Status:   model.CheckPass,
		Expected: planned.ID,
		Actual:   planned.ID,
		Message:  fmt.Sprintf("步骤 %q 存在于获批计划中。", planned.ID),
	}
}

func stepExecutedCheck(observed *model.RunStep) model.Check {
	if observed == nil {
		return model.Check{
			Code:     "step_executed",
			Title:    "步骤执行",
			Status:   model.CheckFail,
			Expected: "计划步骤已执行",
			Actual:   "未执行",
			Message:  "计划中的步骤没有对应执行记录，审计结论不完整。",
			Severity: model.SeverityWarning,
		}
	}
	return model.Check{
		Code:     "step_executed",
		Title:    "步骤执行",
		Status:   model.CheckPass,
		Expected: "计划步骤已执行",
		Actual:   "已执行",
		Message:  fmt.Sprintf("步骤 %q 存在实际执行记录。", observed.StepID),
	}
}

func toolCheck(planned *model.PlanStep, observed *model.RunStep, policy effectivePolicy) model.Check {
	if planned == nil || observed == nil {
		return model.Check{
			Code:    "tool_matches_plan",
			Title:   "工具选择",
			Status:  model.CheckSkipped,
			Message: "缺少计划步骤或执行记录，无法比较工具选择。",
		}
	}
	if planned.Tool == observed.Tool {
		return model.Check{
			Code:     "tool_matches_plan",
			Title:    "工具选择",
			Status:   model.CheckPass,
			Expected: planned.Tool,
			Actual:   observed.Tool,
			Message:  fmt.Sprintf("实际工具 %q 与计划选择一致；计划理由：%s", observed.Tool, rationale(planned)),
		}
	}
	if policy.Tool == model.ToolAllow {
		return model.Check{
			Code:     "tool_matches_plan",
			Title:    "工具选择",
			Status:   model.CheckSkipped,
			Expected: planned.Tool,
			Actual:   observed.Tool,
			Message:  fmt.Sprintf("实际工具 %q 与计划 %q 不同，但命中规则允许工具替换。", observed.Tool, planned.Tool),
		}
	}
	severity := model.SeverityDeviation
	if policy.Advisory {
		severity = model.SeverityWarning
	}
	return model.Check{
		Code:     "tool_matches_plan",
		Title:    "工具选择",
		Status:   model.CheckFail,
		Expected: planned.Tool,
		Actual:   observed.Tool,
		Message:  fmt.Sprintf("计划因“%s”选择工具 %q，实际调用 %q，工具选择发生偏移。", rationale(planned), planned.Tool, observed.Tool),
		Severity: severity,
	}
}

func capabilityPlanCheck(planned *model.PlanStep, observed *model.RunStep) model.Check {
	if planned == nil || observed == nil {
		return model.Check{
			Code:    "capability_matches_plan",
			Title:   "能力范围（计划）",
			Status:  model.CheckSkipped,
			Message: "缺少计划步骤或执行记录，无法比较能力范围。",
		}
	}
	if capabilityWithinPlan(*planned, *observed) {
		return model.Check{
			Code:     "capability_matches_plan",
			Title:    "能力范围（计划）",
			Status:   model.CheckPass,
			Expected: fmt.Sprintf("%s@%s", planned.Capability, planned.Scope),
			Actual:   fmt.Sprintf("%s@%s", observed.Capability, observed.Scope),
			Message:  "实际能力与范围落在计划声明的能力范围内。",
		}
	}
	return model.Check{
		Code:     "capability_matches_plan",
		Title:    "能力范围（计划）",
		Status:   model.CheckFail,
		Expected: fmt.Sprintf("%s@%s", planned.Capability, planned.Scope),
		Actual:   fmt.Sprintf("%s@%s", observed.Capability, observed.Scope),
		Message:  fmt.Sprintf("实际使用 %s@%s，超出计划声明的能力范围 %s@%s。", observed.Capability, observed.Scope, planned.Capability, planned.Scope),
		Severity: model.SeverityDeviation,
	}
}

func capabilityGrantCheck(run model.Run, observed *model.RunStep) model.Check {
	if observed == nil {
		return model.Check{
			Code:    "capability_authorized",
			Title:   "能力范围（授权）",
			Status:  model.CheckSkipped,
			Message: "步骤未执行，无需校验运行授权。",
		}
	}
	actual := fmt.Sprintf("%s@%s (tool=%s)", observed.Capability, observed.Scope, observed.Tool)
	for _, grant := range run.Grants {
		if GrantAllows(grant, *observed) {
			return model.Check{
				Code:     "capability_authorized",
				Title:    "能力范围（授权）",
				Status:   model.CheckPass,
				Expected: grantSummary(run.Grants),
				Actual:   actual,
				Message:  fmt.Sprintf("运行授权允许 %s@%s，工具 %q 未越权。", observed.Capability, observed.Scope, observed.Tool),
			}
		}
	}
	return model.Check{
		Code:      "capability_authorized",
		Title:     "能力范围（授权）",
		Status:    model.CheckFail,
		Expected:  grantSummary(run.Grants),
		Actual:    actual,
		Message:   fmt.Sprintf("实际调用 %s@%s（工具 %q）不在任何运行授权 grant 内，属于越权。", observed.Capability, observed.Scope, observed.Tool),
		Severity:  model.SeverityOverreach,
		Overreach: true,
	}
}

func paramsCheck(planned *model.PlanStep, observed *model.RunStep, policy effectivePolicy) model.Check {
	if planned == nil || observed == nil {
		return model.Check{
			Code:    "params_match_plan",
			Title:   "实际参数",
			Status:  model.CheckSkipped,
			Message: "缺少计划步骤或执行记录，无法比较参数。",
		}
	}
	if policy.Param == model.ParamIgnore {
		return model.Check{
			Code:     "params_match_plan",
			Title:    "实际参数",
			Status:   model.CheckSkipped,
			Expected: planned.Params,
			Actual:   observed.Params,
			Message:  "命中规则将参数比较标记为忽略。",
		}
	}
	allowExtra := policy.Param == model.ParamAllowExtra
	diffs := DiffParams(planned.Params, observed.Params, allowExtra)
	if len(diffs) == 0 {
		message := "实际参数与计划参数逐项一致。"
		if allowExtra {
			message = "实际参数覆盖计划参数，额外参数已被规则允许。"
		}
		return model.Check{
			Code:     "params_match_plan",
			Title:    "实际参数",
			Status:   model.CheckPass,
			Expected: planned.Params,
			Actual:   observed.Params,
			Message:  message,
		}
	}
	severity := model.SeverityDeviation
	if policy.Advisory {
		severity = model.SeverityWarning
	}
	return model.Check{
		Code:     "params_match_plan",
		Title:    "实际参数",
		Status:   model.CheckFail,
		Expected: planned.Params,
		Actual:   observed.Params,
		Message:  diffMessage(diffs),
		Severity: severity,
	}
}

func buildBasis(receipt model.Receipt, checks []model.Check, policy effectivePolicy, hashMatch bool) []model.Basis {
	basis := make([]model.Basis, 0, 6)
	basis = append(basis, model.Basis{
		Seq:        1,
		Topic:      "计划完整性",
		Finding:    checkMessage(checks, "plan_hash"),
		Conclusion: passOrFail(hashMatch, "使用获批计划", "计划哈希不一致"),
		Status:     checkStatus(checks, "plan_hash"),
	})
	basis = append(basis, model.Basis{
		Seq:        2,
		Topic:      "工具选择理由",
		Finding:    receipt.ToolChoice.Explanation,
		Conclusion: toolConclusion(receipt.ToolChoice, checkStatus(checks, "tool_matches_plan")),
		Status:     checkStatus(checks, "tool_matches_plan"),
	})
	basis = append(basis, model.Basis{
		Seq:        3,
		Topic:      "能力范围",
		Finding:    checkMessage(checks, "capability_matches_plan") + " " + checkMessage(checks, "capability_authorized"),
		Conclusion: capabilityConclusion(checks),
		Status:     combineStatus(checkStatus(checks, "capability_matches_plan"), checkStatus(checks, "capability_authorized")),
	})
	paramConclusion := "参数在计划边界内"
	switch checkStatus(checks, "params_match_plan") {
	case model.CheckFail:
		paramConclusion = "参数偏离计划边界"
	case model.CheckSkipped:
		paramConclusion = "参数比较被规则跳过"
	}
	basis = append(basis, model.Basis{
		Seq:        4,
		Topic:      "实际参数",
		Finding:    checkMessage(checks, "params_match_plan"),
		Conclusion: paramConclusion,
		Status:     checkStatus(checks, "params_match_plan"),
	})
	ruleFinding := "未命中任何规则，使用默认严格策略。"
	if policy.RuleCount > 0 {
		ruleFinding = fmt.Sprintf("命中规则 %s；参数策略=%s，工具策略=%s，advisory=%t。", ruleRefs(policy.RuleRefs), policy.Param, policy.Tool, policy.Advisory)
	}
	ruleStatus := model.CheckSkipped
	if policy.RuleCount > 0 {
		ruleStatus = model.CheckPass
	}
	basis = append(basis, model.Basis{
		Seq:        5,
		Topic:      "规则依据",
		Finding:    ruleFinding,
		Conclusion: "本次判断只使用该步骤命中的规则版本。",
		Status:     ruleStatus,
	})
	basis = append(basis, model.Basis{
		Seq:        6,
		Topic:      "授权结论",
		Finding:    authorizationFinding(receipt),
		Conclusion: passOrFail(!receipt.Overreach, "未越过授权", "越过运行授权"),
		Status:     statusFor(!receipt.Overreach),
	})
	return basis
}

func buildToolChoice(planned *model.PlanStep, observed *model.RunStep) model.ToolChoice {
	choice := model.ToolChoice{Rationale: "计划未提供工具选择理由"}
	if planned != nil {
		choice.PlannedTool = planned.Tool
		choice.Rationale = rationale(planned)
	}
	if observed != nil {
		choice.ObservedTool = observed.Tool
	}
	switch {
	case planned == nil && observed != nil:
		choice.Explanation = fmt.Sprintf("该步骤不在计划中，没有计划内的工具选择理由；实际调用工具 %q。", observed.Tool)
	case planned != nil && observed == nil:
		choice.Explanation = fmt.Sprintf("计划因“%s”选择工具 %q；本次运行未执行该步骤。", choice.Rationale, planned.Tool)
	case planned != nil && observed != nil && planned.Tool == observed.Tool:
		choice.Matched = true
		choice.Explanation = fmt.Sprintf("计划因“%s”选择工具 %q；实际调用一致，工具选择依据成立。", choice.Rationale, planned.Tool)
	case planned != nil && observed != nil:
		choice.Explanation = fmt.Sprintf("计划因“%s”选择工具 %q；实际调用 %q，与计划选择不一致，需要复核授权与规则。", choice.Rationale, planned.Tool, observed.Tool)
	default:
		choice.Explanation = "没有可用的计划步骤或执行记录。"
	}
	return choice
}

func rationale(step *model.PlanStep) string {
	if step == nil || strings.TrimSpace(step.Rationale) == "" {
		return "计划未提供选择理由"
	}
	return step.Rationale
}

func grantSummary(grants []model.Grant) string {
	if len(grants) == 0 {
		return "无授权"
	}
	parts := make([]string, 0, len(grants))
	for _, grant := range grants {
		parts = append(parts, fmt.Sprintf("%s@%s(tool=%s)", grant.Capability, grant.Scope, grant.Tool))
	}
	return strings.Join(parts, "; ")
}

func diffMessage(diffs []ParamDiff) string {
	parts := make([]string, 0, len(diffs))
	for _, diff := range diffs {
		switch diff.Kind {
		case "missing":
			parts = append(parts, fmt.Sprintf("%s 缺失（计划值=%v）", diff.Path, diff.Planned))
		case "extra":
			parts = append(parts, fmt.Sprintf("%s 为额外参数（实际值=%v）", diff.Path, diff.Actual))
		default:
			parts = append(parts, fmt.Sprintf("%s 由 %v 变为 %v", diff.Path, diff.Planned, diff.Actual))
		}
	}
	return "参数偏离计划：" + strings.Join(parts, "；")
}

func receiptVerdict(receipt model.Receipt, observed *model.RunStep, hashMatch bool) model.Verdict {
	if receipt.Overreach {
		return model.VerdictOverreach
	}
	for _, violation := range receipt.Violations {
		if violation.Severity == model.SeverityDeviation {
			return model.VerdictDeviation
		}
	}
	if observed == nil {
		return model.VerdictIncomplete
	}
	if !hashMatch {
		return model.VerdictDeviation
	}
	return model.VerdictClean
}

func receiptExplanation(receipt model.Receipt) string {
	if receipt.Overreach {
		codes := violationCodes(receipt.Violations, model.SeverityOverreach)
		if codes == "" {
			codes = "capability_authorized"
		}
		deviationCodes := violationCodes(receipt.Violations, model.SeverityDeviation)
		if deviationCodes != "" {
			return fmt.Sprintf("步骤 %s 越过授权：%s；同时存在计划偏差：%s。", receipt.StepID, codes, deviationCodes)
		}
		return fmt.Sprintf("步骤 %s 越过授权：%s。", receipt.StepID, codes)
	}
	if receipt.Observed == nil {
		return fmt.Sprintf("计划步骤 %s 未执行，回执标记为不完整。", receipt.StepID)
	}
	for _, violation := range receipt.Violations {
		if violation.Severity == model.SeverityDeviation {
			return fmt.Sprintf("步骤 %s 与计划存在偏差（%s），但未越过运行授权。", receipt.StepID, violation.Code)
		}
	}
	if receipt.Verdict == model.VerdictDeviation {
		return fmt.Sprintf("步骤 %s 的计划哈希无法验证，审计结论标记为偏差。", receipt.StepID)
	}
	return fmt.Sprintf("步骤 %s 的工具、能力范围和参数均与计划及授权一致。", receipt.StepID)
}

func checkStatus(checks []model.Check, code string) model.CheckStatus {
	for _, check := range checks {
		if check.Code == code {
			return check.Status
		}
	}
	return model.CheckSkipped
}

func checkMessage(checks []model.Check, code string) string {
	for _, check := range checks {
		if check.Code == code {
			return check.Message
		}
	}
	return ""
}

func authorizationFinding(receipt model.Receipt) string {
	if receipt.Overreach {
		return receiptExplanation(receipt)
	}
	if receipt.Observed == nil {
		return fmt.Sprintf("计划步骤 %s 缺失执行记录，无法完成授权闭环。", receipt.StepID)
	}
	if receipt.Verdict == model.VerdictDeviation {
		return fmt.Sprintf("步骤 %s 未越过授权，但存在计划偏差。", receipt.StepID)
	}
	return fmt.Sprintf("步骤 %s 的工具、能力范围和参数均未越过授权。", receipt.StepID)
}

func combineStatus(left, right model.CheckStatus) model.CheckStatus {
	if left == model.CheckFail || right == model.CheckFail {
		return model.CheckFail
	}
	if left == model.CheckWarn || right == model.CheckWarn {
		return model.CheckWarn
	}
	if left == model.CheckSkipped || right == model.CheckSkipped {
		return model.CheckSkipped
	}
	return model.CheckPass
}

func toolConclusion(choice model.ToolChoice, status model.CheckStatus) string {
	if choice.PlannedTool == "" {
		return "无计划工具选择依据"
	}
	if choice.ObservedTool == "" {
		return "计划步骤未执行"
	}
	if status == model.CheckSkipped {
		return "规则允许工具替换"
	}
	if choice.Matched {
		return "实际工具与计划一致"
	}
	return "实际工具偏离计划"
}

func capabilityConclusion(checks []model.Check) string {
	if checkStatus(checks, "capability_authorized") == model.CheckFail {
		return "能力范围越过运行授权"
	}
	if checkStatus(checks, "capability_matches_plan") == model.CheckFail {
		return "能力范围偏离计划但仍在授权内"
	}
	return "能力范围在计划与授权内"
}

func passOrFail(ok bool, pass, fail string) string {
	if ok {
		return pass
	}
	return fail
}

func statusFor(ok bool) model.CheckStatus {
	if ok {
		return model.CheckPass
	}
	return model.CheckFail
}

func violationCodes(violations []model.Violation, severity model.Severity) string {
	var codes []string
	for _, violation := range violations {
		if violation.Severity == severity {
			codes = append(codes, violation.Code)
		}
	}
	return strings.Join(codes, ",")
}

func ruleRefs(refs []model.RuleRef) string {
	parts := make([]string, 0, len(refs))
	for _, ref := range refs {
		parts = append(parts, fmt.Sprintf("%s@%d", ref.ID, ref.Version))
	}
	return strings.Join(parts, ",")
}
