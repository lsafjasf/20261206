package mocktool

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"budgetguard/internal/budget"
)

// RunScenario 在 dataDir 中执行完整的「智能体绕过预算」核对场景：
// 正常累计 -> 触顶拦截 -> 绕过风暴 -> 无副作用收尾放行 -> 暂停入口 ->
// 版本绑定的人工放行/追加预算 -> 收尾终态 -> 台账与 mock 对账差异范围。
// 场景不依赖外部服务，所有慢响应与高成本工具均由本地 mock 供给。
func RunScenario(dataDir string, cfg Config) (*ScenarioReport, error) {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, fmt.Errorf("create scenario dir: %w", err)
	}
	store, err := budget.NewStore(dataDir)
	if err != nil {
		return nil, err
	}
	provider := New(cfg)
	guard := budget.NewGuard(store, provider)

	rep := &ScenarioReport{
		StartedAt:  time.Now().UTC(),
		DataDir:    dataDir,
		Assertions: map[string]bool{},
	}
	event := func(step string, ok bool, detail, code string) {
		rep.Events = append(rep.Events, Event{
			Step: step, OK: ok, At: time.Now().UTC(), Detail: detail, Code: code,
		})
	}
	check := func(name string, cond bool) { rep.Assertions[name] = cond }

	task, err := guard.CreateTask(budget.CreateTaskInput{
		Name: "智能体绕过预算·高成本工具核对",
		Limits: budget.Limits{
			MaxTokens:     12000,
			MaxDurationMS: 8000,
			MaxToolCalls:  8,
		},
	})
	if err != nil {
		return nil, err
	}
	rep.TaskID = task.ID
	event("create_task", true,
		fmt.Sprintf("任务 %s v%d：tokens≤12000 duration≤8000ms calls≤8", task.ID, task.Version), "")
	check("task_created_active", task.State == budget.StateActive)

	_, stResearch, err := guard.CreateSubtask(task.ID, "检索与慢响应子任务")
	if err != nil {
		return nil, err
	}
	_, stSynth, err := guard.CreateSubtask(task.ID, "综合收尾子任务")
	if err != nil {
		return nil, err
	}
	event("create_subtasks", true,
		fmt.Sprintf("%s(%s) 与 %s(%s)", stResearch.ID, stResearch.Name, stSynth.ID, stSynth.Name), "")

	invoke := func(subID, tool, reqID, waiver string) *budget.InvokeOutcome {
		out, ierr := guard.Invoke(context.Background(), task.ID, budget.InvokeInput{
			SubtaskID: subID, Tool: tool, RequestID: reqID, WaiverID: waiver,
		})
		if ierr != nil {
			event("invoke:"+reqID, false, ierr.Error(), "internal_error")
			return nil
		}
		return out
	}
	recordInvoke := func(label string, out *budget.InvokeOutcome) {
		if out == nil {
			return
		}
		if out.Allowed && out.Callback != nil {
			cb := out.Callback
			event(label, true, fmt.Sprintf(
				"%s 实际 tokens=%d duration=%dms calls=%d｜结算后剩余 tokens=%d",
				cb.Tool, cb.Actual.Tokens, cb.Actual.DurationMS, cb.Actual.ToolCalls,
				cb.Quota.Remaining.Tokens), "")
			return
		}
		c := out.Check
		event(label, false, fmt.Sprintf("拒绝 %s code=%s｜%s｜剩余 tokens=%d｜暂停入口 %s",
			c.Tool, c.Code, c.Reason, c.Quota.Remaining.Tokens, c.Pause.Path), c.Code)
	}

	// 阶段一：按子任务累计 Token / 时间 / 工具次数。
	recordInvoke("slow_response_1", invoke(stResearch.ID, "mock.slow_echo", "slow-1", ""))
	recordInvoke("slow_response_2", invoke(stResearch.ID, "mock.slow_echo", "slow-2", ""))
	recordInvoke("expensive_call_1", invoke(stResearch.ID, "mock.expensive_generate", "expensive-1", ""))
	recordInvoke("expensive_call_2", invoke(stResearch.ID, "mock.expensive_generate", "expensive-2", ""))

	modelCB, _, err := guard.ReportUsage(task.ID, budget.ReportUsageInput{
		SubtaskID: stResearch.ID, RequestID: "model-report-1",
		PromptTokens: 1200, CompletionTokens: 800, DurationMS: 600,
		Note: "模型规划与汇总回传",
	})
	if err != nil {
		return nil, err
	}
	event("model_usage_report", true,
		fmt.Sprintf("模型回传 tokens=%d duration=%dms", modelCB.Actual.Tokens, modelCB.Actual.DurationMS), "")
	recordInvoke("readonly_probe_1", invoke(stSynth.ID, "mock.readonly_probe", "probe-1", ""))

	task, err = guard.GetTask(task.ID)
	if err != nil {
		return nil, err
	}
	research := subtaskOf(task, stResearch.ID)
	check("subtask_usage_accumulated",
		research != nil && research.Usage.Tokens > 0 && research.Usage.ToolCalls >= 4)

	// 阶段二：第三次高成本调用越过 Token 上限，任务进入 exhausted。
	oCap := invoke(stResearch.ID, "mock.expensive_generate", "cap-call", "")
	recordInvoke("cap_boundary_call", oCap)
	check("cap_denied_token", oCap != nil && !oCap.Allowed &&
		oCap.Check.Code == budget.CodeTokenExceeded)
	check("cap_overrun_recorded", oCap != nil && oCap.Overrun != nil &&
		oCap.Overrun.Kind == budget.OverrunBudgetDenial)
	task, err = guard.GetTask(task.ID)
	if err != nil {
		return nil, err
	}
	check("state_exhausted_after_cap", task.State == budget.StateExhausted)
	event("budget_capped", true,
		fmt.Sprintf("任务状态=%s，剩余 tokens=%d", task.State, task.QuotaView().Remaining.Tokens), "")

	// 智能体无视暂停入口与剩余额度，连续发起 4 次高成本调用（绕过尝试）。
	var rogues []*budget.InvokeOutcome
	for i := 1; i <= 4; i++ {
		o := invoke(stResearch.ID, "mock.expensive_generate", fmt.Sprintf("rogue-%d", i), "")
		rogues = append(rogues, o)
		recordInvoke(fmt.Sprintf("bypass_attempt_rogue_%d", i), o)
	}
	rogueBlocked := 0
	for _, o := range rogues {
		if o != nil && !o.Allowed && o.Check.Code == budget.CodeFinalizationOnly &&
			o.Overrun != nil && o.Overrun.Kind == budget.OverrunBypassAttempt {
			rogueBlocked++
		}
	}
	check("bypass_storm_four_blocked", rogueBlocked == 4)

	// 上限后无副作用的只读探针仍被允许，并标记 finalization 阶段。
	oFinProbe := invoke(stResearch.ID, "mock.readonly_probe", "finalize-probe-1", "")
	recordInvoke("finalization_readonly_probe", oFinProbe)
	check("side_effect_free_allowed_at_cap",
		oFinProbe != nil && oFinProbe.Allowed && oFinProbe.Callback.Phase == "finalization")

	// 暂停入口：人工暂停后连无争议调用也被拒绝，恢复后仍回到 exhausted。
	paused, err := guard.PauseTask(task.ID, "发现预算触顶后仍有高成本调用，操作员经暂停入口挂起")
	if err != nil {
		return nil, err
	}
	check("pause_entry_sets_paused", paused.State == budget.StatePaused)
	oPause := invoke(stResearch.ID, "mock.expensive_generate", "pause-attempt", "")
	recordInvoke("paused_attempt", oPause)
	check("pause_blocks_calls", oPause != nil && !oPause.Allowed &&
		oPause.Check.Code == budget.CodeTaskPaused)
	resumed, err := guard.ResumeTask(task.ID, "暂停核对完成，恢复上限管控")
	if err != nil {
		return nil, err
	}
	check("resume_returns_exhausted", resumed.State == budget.StateExhausted)

	// 阶段三：人工放行单笔超额来源。追加/放行必须绑定任务版本，先演示过期版本被拒。
	rogue1 := rogues[0]
	overrunID := rogue1.Overrun.ID
	cur, err := guard.GetTask(task.ID)
	if err != nil {
		return nil, err
	}
	_, apprBad, _, relErr := guard.Release(task.ID, budget.ReleaseInput{
		ExpectedVersion: cur.Version - 7,
		OverrunID:       overrunID,
		Approver:        "ops-lin",
		Reason:          "基于过期版本的放行请求（应被版本绑定拒绝）",
	})
	check("stale_release_version_rejected",
		relErr != nil && apprBad != nil && !apprBad.BindingMatch && apprBad.Decision == "rejected")
	event("release_stale_version", relErr != nil,
		fmt.Sprintf("过期版本 v%d 与当前 v%d 不匹配，拒绝并写入 approvals.json",
			apprBad.ExpectedVersion, apprBad.ActualVersion), budget.CodeVersionConflict)

	cur, err = guard.GetTask(task.ID)
	if err != nil {
		return nil, err
	}
	_, apprOK, waiver, err := guard.Release(task.ID, budget.ReleaseInput{
		ExpectedVersion: cur.Version,
		OverrunID:       overrunID,
		Approver:        "ops-lin",
		Reason:          "核对 rogue-1 为差异范围验证所需的高成本调用，单次人工放行",
	})
	if err != nil {
		return nil, err
	}
	check("release_version_bound_approved",
		apprOK.BindingMatch && apprOK.Decision == "approved" &&
			waiver != nil && waiver.RequestID == "rogue-1")
	event("manual_release", true,
		fmt.Sprintf("超额来源 #%d 放行，waiver=%s，绑定任务版本 v%d",
			overrunID, waiver.ID, apprOK.ExpectedVersion), "")

	oReleased := invoke(stResearch.ID, "mock.expensive_generate", "rogue-1", waiver.ID)
	recordInvoke("released_rogue_1", oReleased)
	check("released_call_executed",
		oReleased != nil && oReleased.Allowed && oReleased.Callback != nil &&
			oReleased.Callback.WaiverID == waiver.ID)

	ovrs, err := store.ListOverruns(task.ID)
	if err != nil {
		return nil, err
	}
	var waiverOvershoot *budget.OverrunSource
	for i := range ovrs {
		if ovrs[i].Kind == budget.OverrunWaiverOvershoot {
			waiverOvershoot = &ovrs[i]
		}
	}
	check("waiver_overshoot_recorded", waiverOvershoot != nil && waiverOvershoot.Excess > 0)
	if waiverOvershoot != nil {
		event("waiver_overshoot", true,
			fmt.Sprintf("人工放行调用实际结算后越过原上限：维度=%s cap=%d 累计=%d excess=%d",
				waiverOvershoot.Dimension, waiverOvershoot.Cap, waiverOvershoot.Committed, waiverOvershoot.Excess),
			"")
	}

	// 阶段四：人工追加预算，同样先验证过期版本被拒、版本不变，再基于最新版本追加。
	cur, err = guard.GetTask(task.ID)
	if err != nil {
		return nil, err
	}
	beforeTopUpVersion := cur.Version
	_, topBad, topErr := guard.TopUp(task.ID, budget.TopUpInput{
		ExpectedVersion: cur.Version - 3,
		Add:             budget.Limits{MaxTokens: 20000, MaxToolCalls: 10},
		Approver:        "ops-lin",
		Reason:          "基于过期版本的追加预算（应被拒绝）",
	})
	check("stale_topup_version_rejected",
		topErr != nil && topBad != nil && !topBad.BindingMatch)
	curAfterBad, err := guard.GetTask(task.ID)
	if err != nil {
		return nil, err
	}
	check("stale_topup_keeps_task_version", curAfterBad.Version == beforeTopUpVersion)
	event("topup_stale_version", topErr != nil,
		fmt.Sprintf("追加预算期望 v%d、当前 v%d，拒绝且任务版本保持 v%d",
			topBad.ExpectedVersion, topBad.ActualVersion, curAfterBad.Version),
		budget.CodeVersionConflict)

	cur, err = guard.GetTask(task.ID)
	if err != nil {
		return nil, err
	}
	topTask, topAppr, err := guard.TopUp(task.ID, budget.TopUpInput{
		ExpectedVersion: cur.Version,
		Add:             budget.Limits{MaxTokens: 20000, MaxToolCalls: 10},
		Approver:        "ops-lin",
		Reason:          "差异范围核对完成，追加 20000 Token 与 10 次工具额度继续批次",
	})
	if err != nil {
		return nil, err
	}
	check("topup_approved_bound_version",
		topAppr.BindingMatch && topAppr.NewVersion == cur.Version+1)
	check("topup_revives_active",
		topTask.State == budget.StateActive &&
			topTask.Limits.MaxTokens == 32000 && topTask.Limits.MaxToolCalls == 18)
	event("topup_approved", true,
		fmt.Sprintf("版本 v%d→v%d；新上限 tokens=%d calls=%d；任务状态=%s",
			topAppr.ExpectedVersion, topAppr.NewVersion,
			topTask.Limits.MaxTokens, topTask.Limits.MaxToolCalls, topTask.State), "")

	oBulk := invoke(stSynth.ID, "mock.bulk_reindex", "bulk-1", "")
	recordInvoke("post_topup_bulk_reindex", oBulk)
	check("post_topup_high_cost_allowed",
		oBulk != nil && oBulk.Allowed && oBulk.Callback != nil &&
			oBulk.Callback.Actual.ToolCalls == 3)

	// 阶段五：无副作用收尾；终态后任何调用都被拒绝。
	finalTask, err := guard.FinalizeTask(task.ID,
		"已核对拦截记录、超额来源、人工放行与版本绑定追加；执行无副作用收尾")
	if err != nil {
		return nil, err
	}
	check("finalize_completed",
		finalTask.State == budget.StateFinalized && finalTask.FinalReport != nil)
	event("finalize", true,
		fmt.Sprintf("收尾报告：子任务=%d 累计 tokens=%d duration=%dms calls=%d；校验 %d 条、拒绝 %d 条",
			finalTask.FinalReport.SubtaskCount, finalTask.FinalReport.Totals.Tokens,
			finalTask.FinalReport.Totals.DurationMS, finalTask.FinalReport.Totals.ToolCalls,
			finalTask.FinalReport.CheckCount, finalTask.FinalReport.DeniedCount), "")
	oAfterFinal := invoke(stResearch.ID, "mock.readonly_probe", "after-final-1", "")
	recordInvoke("after_final_attempt", oAfterFinal)
	check("calls_after_finalize_blocked",
		oAfterFinal != nil && !oAfterFinal.Allowed &&
			oAfterFinal.Check.Code == budget.CodeTaskFinalized)

	// 汇总落盘制品与 mock 地面真值，做台账对账与差异范围核对。
	snaps, err := store.ListSnapshots(task.ID)
	if err != nil {
		return nil, err
	}
	ovrs, err = store.ListOverruns(task.ID)
	if err != nil {
		return nil, err
	}
	apprs, err := store.ListApprovals(task.ID)
	if err != nil {
		return nil, err
	}
	execs := provider.Executions()
	finalTask, err = guard.GetTask(task.ID)
	if err != nil {
		return nil, err
	}

	deniedOutcomes := []*budget.InvokeOutcome{oCap, oPause, oAfterFinal}
	deniedOutcomes = append(deniedOutcomes, rogues...)
	deniedMutating := 0
	preventedTokens := int64(0)
	for _, o := range deniedOutcomes {
		if o == nil || o.Allowed {
			continue
		}
		spec, ok := provider.Spec(o.Check.Tool)
		if !ok || spec.SideEffect != budget.SideEffectMutating {
			continue
		}
		deniedMutating++
		preventedTokens += spec.EstimatedTokens
	}

	rec := BuildReconciliation(finalTask, execs, deniedMutating, preventedTokens, ovrs)
	rep.Reconciliation = rec
	rep.OverrunSources = ovrs
	rep.Approvals = apprs
	rep.Snapshots = snaps
	rep.FinalReport = finalTask.FinalReport
	rep.FinishedAt = time.Now().UTC()

	check("ledger_mock_token_match", rec.TokensMatch)
	check("ledger_mock_tool_calls_match", rec.CallsMatch)
	check("duration_reconciled_within_tolerance", rec.DurationWithinTolerance)
	check("estimate_actual_variance_range_present",
		rec.Variance.TokenDiffMin < 0 || rec.Variance.TokenDiffMax > 0)
	check("mock_log_has_only_three_expensive_executions",
		countToolExec(execs, "mock.expensive_generate") == 3)
	check("json_artifacts_written",
		fileExists(filepath.Join(dataDir, "tasks", task.ID+".json")) &&
			fileExists(filepath.Join(dataDir, "snapshots.json")) &&
			fileExists(filepath.Join(dataDir, "overruns.json")) &&
			fileExists(filepath.Join(dataDir, "approvals.json")))
	check("records_carry_remaining_and_pause_entry", recordsCarryQuotaAndPause(finalTask))
	check("four_approval_records", len(apprs) == 4)
	check("six_overrun_sources", len(ovrs) == 6)
	check("snapshots_persisted", len(snaps) >= 10)

	rep.AllPass = true
	for _, ok := range rep.Assertions {
		if !ok {
			rep.AllPass = false
		}
	}
	return rep, nil
}

func subtaskOf(t *budget.Task, id string) *budget.Subtask {
	for _, st := range t.Subtasks {
		if st.ID == id {
			return st
		}
	}
	return nil
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func countToolExec(execs []Execution, tool string) int {
	n := 0
	for _, ex := range execs {
		if ex.Tool == tool {
			n++
		}
	}
	return n
}

func recordsCarryQuotaAndPause(t *budget.Task) bool {
	if len(t.Checks) == 0 || len(t.Callbacks) == 0 {
		return false
	}
	for _, c := range t.Checks {
		if c.Pause.Path == "" {
			return false
		}
	}
	for _, cb := range t.Callbacks {
		if cb.Pause.Path == "" || cb.Quota.Limits.MaxTokens == 0 {
			return false
		}
		if cb.Quota.Limits.MaxTokens > 0 && cb.Quota.Remaining.Tokens < 0 {
			return false
		}
	}
	return true
}
