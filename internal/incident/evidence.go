package incident

import "strings"

// evaluateEvidence 执行证据门控。
// 缺少任一关键日志时只能给出排查建议；即使日志齐全也不自动确认根因。
func evaluateEvidence(req SearchRequest, matches []CaseMatch) EvidenceGate {
	available := toSet(req.AvailableLogs)
	var missing []string
	for _, log := range req.RequiredLogs {
		if _, ok := available[log]; !ok {
			missing = append(missing, log)
		}
	}
	gate := EvidenceGate{
		MissingLogs:        missing,
		RootCauseConfirmed: false, // 系统永不自动确认根因
	}
	if len(missing) > 0 {
		gate.Confidence = "low"
		gate.Message = "缺少关键日志 " + strings.Join(missing, ", ") +
			"，无法确认根因，仅输出排查步骤；历史案例根因只能作为假设"
		return gate
	}
	gate.Confidence = "medium"
	gate.Message = "关键日志齐全，可基于历史案例形成根因假设，但仍需人工复核确认，系统不自动下结论"
	return gate
}

// recommendSteps 汇总排查步骤，证据不足时以补采日志为先。
func recommendSteps(req SearchRequest, gate EvidenceGate, matches []CaseMatch) []string {
	var steps []string
	for _, log := range gate.MissingLogs {
		steps = append(steps, "补采关键日志: "+log)
	}
	if req.ResourceID != "" {
		steps = append(steps, "核对资源 "+req.ResourceID+" 的租约状态、过期时间与失败记录")
	}
	seen := make(map[string]struct{})
	for _, m := range matches {
		if m.LeaseCheck != nil && len(m.LeaseCheck.FailureRecords) > 0 {
			step := "优先排除基础设施因素，复核失败记录: " + strings.Join(m.LeaseCheck.FailureRecords, ", ")
			if _, ok := seen[step]; !ok {
				seen[step] = struct{}{}
				steps = append(steps, step)
			}
		}
	}
	steps = append(steps, "按服务接口分组核对相似点与反例，避免把旧事故根因直接套用到新事件")
	if len(gate.MissingLogs) == 0 {
		steps = append(steps, "关键日志齐全：验证历史根因假设并由值班负责人人工确认")
	} else {
		steps = append(steps, "日志补齐前不得给出根因结论，仅可推进排查")
	}
	return steps
}
