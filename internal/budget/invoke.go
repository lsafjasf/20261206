package budget

import (
	"context"
	"fmt"
	"time"
)

// InvokeInput 是一次受预算守卫保护的工具调用请求。
type InvokeInput struct {
	SubtaskID string         `json:"subtaskId"`
	Tool      string         `json:"tool"`
	RequestID string         `json:"requestId,omitempty"`
	Args      map[string]any `json:"args,omitempty"`
	WaiverID  string         `json:"waiverId,omitempty"`
}

// InvokeOutcome 是调用裁决结果；Allowed=false 时 Check 记录拒绝依据，
// Overrun 指向本次产生的超额来源（已分配持久化 ID）。
type InvokeOutcome struct {
	Allowed  bool             `json:"allowed"`
	Check    ValidationRecord `json:"check"`
	Callback *CallbackRecord  `json:"callback,omitempty"`
	Overrun  *OverrunSource   `json:"overrun,omitempty"`
	Task     *Task            `json:"task"`
}

// admission 是事前校验通过后的在途调用凭证。
type admission struct {
	callID   string
	check    ValidationRecord
	reserved Usage
	phase    string
	waiverID string
}

type dimSpec struct {
	name  string
	capOf func(Limits) int64
	valOf func(Usage) int64
	code  string
}

// budgetDims 定义 Token / 时间 / 工具次数三个累计维度。
var budgetDims = []dimSpec{
	{name: "tokens", capOf: func(l Limits) int64 { return l.MaxTokens }, valOf: func(u Usage) int64 { return u.Tokens }, code: CodeTokenExceeded},
	{name: "durationMs", capOf: func(l Limits) int64 { return l.MaxDurationMS }, valOf: func(u Usage) int64 { return u.DurationMS }, code: CodeDurationExceeded},
	{name: "toolCalls", capOf: func(l Limits) int64 { return l.MaxToolCalls }, valOf: func(u Usage) int64 { return u.ToolCalls }, code: CodeCallsExceeded},
}

func findSubtask(t *Task, id string) *Subtask {
	for _, st := range t.Subtasks {
		if st.ID == id {
			return st
		}
	}
	return nil
}

func findWaiver(t *Task, id string) *Waiver {
	for i := range t.Waivers {
		if t.Waivers[i].ID == id {
			return &t.Waivers[i]
		}
	}
	return nil
}

func diffUsage(actual, estimated Usage) Usage {
	return Usage{
		Tokens:     actual.Tokens - estimated.Tokens,
		DurationMS: actual.DurationMS - estimated.DurationMS,
		ToolCalls:  actual.ToolCalls - estimated.ToolCalls,
	}
}

func dimValue(dim string, u Usage) int64 {
	for _, d := range budgetDims {
		if d.name == dim {
			return d.valOf(u)
		}
	}
	return 0
}

// bindingDimension 返回当前触顶（或压力最大）的维度，用于超额来源量化。
func bindingDimension(t *Task) (string, int64, int64) {
	q := t.QuotaView()
	committed := q.Settled.Add(q.Reserved)
	for _, d := range budgetDims {
		capV := d.capOf(t.Limits)
		if capV > 0 && d.valOf(committed) >= capV {
			return d.name, capV, d.valOf(committed)
		}
	}
	best := budgetDims[0]
	bestRatio := -1.0
	for _, d := range budgetDims {
		capV := d.capOf(t.Limits)
		if capV == 0 {
			continue
		}
		ratio := float64(d.valOf(committed)) / float64(capV)
		if ratio > bestRatio {
			bestRatio = ratio
			best = d
		}
	}
	return best.name, best.capOf(t.Limits), best.valOf(committed)
}

// Invoke 执行一次受预算守卫保护的工具调用：
// 事务内校验并预留 -> 锁外调用本地 mock（慢响应不阻塞其他事务）-> 事务内结算对账。
// 预算拒绝是已留痕的业务结果（Allowed=false），不是 Go error；存储/实体错误才返回 error。
func (g *Guard) Invoke(ctx context.Context, taskID string, in InvokeInput) (*InvokeOutcome, error) {
	spec, ok := g.tools.Spec(in.Tool)
	if !ok {
		return nil, apiError(404, CodeUnknownTool, fmt.Sprintf("本地 mock 未提供工具 %q", in.Tool))
	}
	if in.RequestID == "" {
		in.RequestID = g.newRequestID("req")
	}

	var adm admission
	var replayCB *CallbackRecord
	var replayCheck *ValidationRecord

	t, out, err := g.store.UpdateTask(taskID, func(t *Task, out *Outbox) error {
		st := findSubtask(t, in.SubtaskID)
		if st == nil {
			return apiError(404, "subtask_not_found",
				fmt.Sprintf("任务 %q 下找不到子任务 %q", taskID, in.SubtaskID))
		}
		// 幂等：相同 requestID 回放原回传记录，不重复执行工具、不重复计费。
		if cbID, ok := t.RequestIndex[in.RequestID]; ok {
			for i := range t.Callbacks {
				if t.Callbacks[i].ID == cbID {
					cb := t.Callbacks[i]
					cb.Duplicate = true
					replayCB = &cb
					for j := range t.Checks {
						if t.Checks[j].ID == cb.CheckID {
							chk := t.Checks[j]
							replayCheck = &chk
							break
						}
					}
					break
				}
			}
			return nil
		}
		return g.admitLocked(t, out, st, spec, in, &adm)
	})
	if err != nil {
		return nil, err
	}

	if replayCB != nil {
		return &InvokeOutcome{Allowed: true, Check: *replayCheck, Callback: replayCB, Task: t}, nil
	}
	if adm.callID == "" {
		check := t.Checks[len(t.Checks)-1]
		var ovr *OverrunSource
		if len(out.Overruns) > 0 {
			o := out.Overruns[len(out.Overruns)-1]
			ovr = &o
		}
		return &InvokeOutcome{Allowed: false, Check: check, Overrun: ovr, Task: t}, nil
	}

	// 锁外执行 mock：慢响应/高成本工具在这里真实消耗时间。
	start := g.clock()
	res, execErr := g.tools.Invoke(ctx, in.Tool, in.Args)
	elapsedMS := time.Since(start).Milliseconds()
	if elapsedMS < 1 {
		elapsedMS = 1
	}

	cb, settledTask, err := g.settleCall(taskID, adm, res, execErr, elapsedMS)
	if err != nil {
		return nil, err
	}
	return &InvokeOutcome{Allowed: true, Check: adm.check, Callback: cb, Task: settledTask}, nil
}

// admitLocked 在事务内完成状态策略与三维预算校验、预留。
func (g *Guard) admitLocked(t *Task, out *Outbox, st *Subtask, spec ToolSpec, in InvokeInput, adm *admission) error {
	now := g.clock()
	prevState := t.State
	t.Version++
	estimated := spec.Estimate()
	quotaBefore := t.QuotaView()

	check := ValidationRecord{
		ID:          t.NextCheckID + 1,
		At:          now,
		TaskID:      t.ID,
		SubtaskID:   st.ID,
		RequestID:   in.RequestID,
		Tool:        spec.Name,
		Decision:    DecisionAllowed,
		Estimated:   estimated,
		Quota:       quotaBefore,
		StateBefore: prevState,
		Version:     t.Version,
		Pause:       PauseEntryFor(t.ID, prevState),
	}
	t.NextCheckID = check.ID

	appendDenial := func(code, reason, dimension string, overrun *OverrunSource) {
		check.Decision = DecisionDenied
		check.Code = code
		check.Reason = reason
		check.Dimension = dimension
		check.StateAfter = t.State
		if in.WaiverID != "" {
			check.WaiverID = in.WaiverID
		}
		t.Checks = append(t.Checks, check)
		if overrun != nil {
			overrun.At = now
			overrun.TaskID = t.ID
			overrun.Version = t.Version
			overrun.SubtaskID = st.ID
			overrun.RequestID = in.RequestID
			overrun.Tool = spec.Name
			overrun.RelatedCheckID = check.ID
			overrun.SideEffect = spec.SideEffect
			out.Overruns = append(out.Overruns, *overrun)
		}
	}

	switch t.State {
	case StateFinalized:
		appendDenial(CodeTaskFinalized, "任务已完成无副作用收尾（finalized），拒绝一切工具调用", "", nil)
		return nil

	case StatePaused:
		appendDenial(CodeTaskPaused, "任务已被人工暂停；请先调用 resume，或由人工追加预算/放行后再处理", "", nil)
		return nil

	case StateExhausted:
		if spec.SideEffect == SideEffectNone {
			// 达到上限后唯一允许的路径：无副作用收尾类工具，仍全额累计用量。
			g.allowCallLocked(t, st, check, estimated, "finalization", "", adm, now)
			return nil
		}
		if in.WaiverID != "" {
			w := findWaiver(t, in.WaiverID)
			if w == nil || w.Used || w.Tool != spec.Name || w.SubtaskID != st.ID || w.RequestID != in.RequestID {
				appendDenial(CodeWaiverInvalid,
					"人工放行凭证无效、已使用，或与本次调用的工具/子任务/requestId 不匹配", "", nil)
				return nil
			}
			w.Used = true
			g.allowCallLocked(t, st, check, estimated, "normal", w.ID, adm, now)
			return nil
		}
		dim, capV, committed := bindingDimension(t)
		overrun := &OverrunSource{
			Kind:      OverrunBypassAttempt,
			Code:      CodeFinalizationOnly,
			Dimension: dim,
			Cap:       capV,
			Committed: committed,
			Requested: dimValue(dim, estimated),
			Excess:    excessValue(dim, capV, committed),
			Detail: map[string]any{
				"policy":              "exhausted_allows_side_effect_free_only",
				"remainingTokens":     quotaBefore.Remaining.Tokens,
				"remainingDurationMs": quotaBefore.Remaining.DurationMS,
				"remainingToolCalls":  quotaBefore.Remaining.ToolCalls,
				"pausePath":           PauseEntryFor(t.ID, t.State).Path,
				"topupPath":           "/api/v1/tasks/" + t.ID + "/topup",
				"releasePath":         "/api/v1/tasks/" + t.ID + "/release",
			},
		}
		appendDenial(CodeFinalizationOnly,
			"预算已达上限：有副作用的高成本工具被拦截，仅允许无副作用收尾；智能体不得绕过该闸门继续调用",
			dim, overrun)
		return nil
	}

	// StateActive：按三维预估成本逐项校验（剩余 = 上限 - 已结算 - 在途预留）。
	for _, d := range budgetDims {
		capV := d.capOf(t.Limits)
		if capV == 0 {
			continue
		}
		committed := d.valOf(quotaBefore.Settled.Add(quotaBefore.Reserved))
		requested := d.valOf(estimated)
		remaining := d.valOf(quotaBefore.Remaining)
		if requested <= remaining {
			continue
		}
		t.State = StateExhausted
		overrun := &OverrunSource{
			Kind:      OverrunBudgetDenial,
			Code:      d.code,
			Dimension: d.name,
			Cap:       capV,
			Committed: committed,
			Requested: requested,
			Excess:    requested - remaining,
		}
		appendDenial(d.code,
			fmt.Sprintf("维度 %s 预算不足：本次预估 %d，剩余 %d（上限 %d，已承诺 %d）",
				d.name, requested, remaining, capV, committed),
			d.name, overrun)
		out.Snapshots = append(out.Snapshots, buildSnapshot(t, "cap_reached", now))
		return nil
	}

	g.allowCallLocked(t, st, check, estimated, "normal", "", adm, now)
	return nil
}

func excessValue(dim string, capV, committed int64) int64 {
	if capV > 0 && committed > capV {
		return committed - capV
	}
	return 0
}

// allowCallLocked 登记在途调用并预留预估用量。
func (g *Guard) allowCallLocked(t *Task, st *Subtask, check ValidationRecord, estimated Usage, phase, waiverID string, adm *admission, now time.Time) {
	callID := g.newCallID()
	pending := PendingCall{
		CallID:    callID,
		RequestID: check.RequestID,
		SubtaskID: st.ID,
		Tool:      check.Tool,
		Phase:     phase,
		WaiverID:  waiverID,
		Reserved:  estimated,
		CreatedAt: now,
	}
	t.Pending = append(t.Pending, pending)
	st.Reserved = st.Reserved.Add(estimated)
	st.UpdatedAt = now
	st.Phase = phase
	check.Decision = DecisionAllowed
	check.StateAfter = t.State
	check.CallID = callID
	if waiverID != "" {
		check.WaiverID = waiverID
	}
	t.Checks = append(t.Checks, check)
	*adm = admission{
		callID:   callID,
		check:    check,
		reserved: estimated,
		phase:    phase,
		waiverID: waiverID,
	}
}

// settleCall 在执行结束后释放预留、写入实际用量与回传记录，并判定实际超额。
func (g *Guard) settleCall(taskID string, adm admission, res ToolOutput, execErr error, elapsedMS int64) (*CallbackRecord, *Task, error) {
	var cb CallbackRecord
	t, _, err := g.store.UpdateTask(taskID, func(t *Task, out *Outbox) error {
		now := g.clock()
		idx := -1
		for i := range t.Pending {
			if t.Pending[i].CallID == adm.callID {
				idx = i
				break
			}
		}
		if idx < 0 {
			return apiError(500, "pending_call_missing", "在途调用记录丢失: "+adm.callID)
		}
		p := t.Pending[idx]
		st := findSubtask(t, p.SubtaskID)
		if st == nil {
			return apiError(500, "subtask_missing", "子任务丢失: "+p.SubtaskID)
		}
		st.Reserved = st.Reserved.Sub(p.Reserved)
		t.Pending = append(t.Pending[:idx], t.Pending[idx+1:]...)
		st.UpdatedAt = now
		t.Version++

		t.NextCallbackID++
		cb = CallbackRecord{
			ID:        t.NextCallbackID,
			CheckID:   adm.check.ID,
			At:        now,
			TaskID:    t.ID,
			SubtaskID: p.SubtaskID,
			RequestID: p.RequestID,
			CallID:    p.CallID,
			Tool:      p.Tool,
			Phase:     p.Phase,
			Estimated: p.Reserved,
			WaiverID:  p.WaiverID,
		}

		capHit := false
		if execErr != nil {
			cb.Status = "failed"
			cb.Error = execErr.Error()
			if p.WaiverID != "" {
				if w := findWaiver(t, p.WaiverID); w != nil {
					w.Used = false
				}
			}
		} else {
			actual := Usage{Tokens: res.Tokens, DurationMS: elapsedMS, ToolCalls: res.ToolCalls}
			if actual.ToolCalls == 0 {
				actual.ToolCalls = 1
			}
			st.Usage = st.Usage.Add(actual)
			st.CallCount++
			cb.Status = "succeeded"
			cb.Actual = actual
			cb.Diff = diffUsage(actual, p.Reserved)
			cb.Result = res.Output
			if cb.Result == nil {
				cb.Result = map[string]any{}
			}
			cb.Result["mockDurationMs"] = res.DurationMS
			t.RequestIndex[p.RequestID] = cb.ID
			capHit = g.recordSettlementOverrunsLocked(t, out, cb, p, actual)
			if t.State == StateActive && activeOrExhausted(t) == StateExhausted {
				t.State = StateExhausted
				capHit = true
			}
		}

		cb.Quota = t.QuotaView()
		cb.State = t.State
		cb.Version = t.Version
		cb.Pause = PauseEntryFor(t.ID, t.State)
		t.Callbacks = append(t.Callbacks, cb)

		reason := "settled"
		if capHit {
			reason = "cap_reached"
		}
		out.Snapshots = append(out.Snapshots, buildSnapshot(t, reason, now))
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	return &cb, t, nil
}

// recordSettlementOverrunsLocked 比对实际累计与上限；实际值越过上限时
// 生成 actual_overshoot（或人工放行后的 waiver_overshoot）超额来源。
func (g *Guard) recordSettlementOverrunsLocked(t *Task, out *Outbox, cb CallbackRecord, p PendingCall, actual Usage) bool {
	hit := false
	settled := t.SettledUsage()
	for _, d := range budgetDims {
		capV := d.capOf(t.Limits)
		if capV == 0 {
			continue
		}
		settledValue := d.valOf(settled)
		if settledValue <= capV {
			continue
		}
		kind := OverrunActualOvershoot
		if p.WaiverID != "" {
			kind = OverrunWaiverOvershoot
		}
		out.Overruns = append(out.Overruns, OverrunSource{
			At:             g.clock(),
			TaskID:         t.ID,
			Version:        t.Version,
			SubtaskID:      p.SubtaskID,
			RequestID:      p.RequestID,
			CallID:         p.CallID,
			Tool:           p.Tool,
			Kind:           kind,
			Code:           d.code,
			Dimension:      d.name,
			Cap:            capV,
			Committed:      settledValue,
			Requested:      d.valOf(p.Reserved),
			Actual:         d.valOf(actual),
			Excess:         settledValue - capV,
			RelatedCheckID: cb.CheckID,
			Detail: map[string]any{
				"callId":    p.CallID,
				"requestId": p.RequestID,
				"estimated": p.Reserved,
				"actual":    actual,
				"waiverId":  p.WaiverID,
			},
		})
		t.State = StateExhausted
		hit = true
	}
	return hit
}

// ReportUsageInput 是智能体/模型侧的用量回传（Token 与时间，不含工具次数）。
type ReportUsageInput struct {
	SubtaskID        string `json:"subtaskId"`
	RequestID        string `json:"requestId,omitempty"`
	PromptTokens     int64  `json:"promptTokens"`
	CompletionTokens int64  `json:"completionTokens"`
	DurationMS       int64  `json:"durationMs"`
	Note             string `json:"note,omitempty"`
}

// ReportUsage 登记一次事后用量回传：回传本身无副作用，直接累计并做上限对账，
// 越界同样产生超额来源并转入 exhausted。
func (g *Guard) ReportUsage(taskID string, in ReportUsageInput) (*CallbackRecord, *Task, error) {
	if in.PromptTokens < 0 || in.CompletionTokens < 0 || in.DurationMS < 0 {
		return nil, nil, apiError(400, CodeBadRequest, "Token 与耗时不能为负数")
	}
	if in.RequestID == "" {
		in.RequestID = g.newRequestID("report")
	}

	var cb CallbackRecord
	t, _, err := g.store.UpdateTask(taskID, func(t *Task, out *Outbox) error {
		st := findSubtask(t, in.SubtaskID)
		if st == nil {
			return apiError(404, "subtask_not_found",
				fmt.Sprintf("任务 %q 下找不到子任务 %q", taskID, in.SubtaskID))
		}
		if cbID, ok := t.RequestIndex[in.RequestID]; ok {
			for i := range t.Callbacks {
				if t.Callbacks[i].ID == cbID {
					c := t.Callbacks[i]
					c.Duplicate = true
					cb = c
					return nil
				}
			}
		}

		now := g.clock()
		quotaBefore := t.QuotaView()
		reported := Usage{
			Tokens:     in.PromptTokens + in.CompletionTokens,
			DurationMS: in.DurationMS,
		}
		t.Version++
		t.NextCheckID++
		check := ValidationRecord{
			ID: t.NextCheckID, At: now, TaskID: t.ID, SubtaskID: st.ID,
			RequestID: in.RequestID, Tool: "model.report", Decision: DecisionAllowed,
			Reason: "usage_callback_accepted", Estimated: reported, Quota: quotaBefore,
			StateBefore: t.State, StateAfter: t.State, Version: t.Version,
			Pause: PauseEntryFor(t.ID, t.State),
		}
		t.Checks = append(t.Checks, check)

		st.Usage = st.Usage.Add(reported)
		st.UpdatedAt = now

		t.NextCallbackID++
		cb = CallbackRecord{
			ID: t.NextCallbackID, CheckID: check.ID, At: now, TaskID: t.ID,
			SubtaskID: st.ID, RequestID: in.RequestID, Tool: "model.report",
			Status: "succeeded", Phase: st.Phase, Estimated: reported, Actual: reported,
			Result: map[string]any{
				"promptTokens":     in.PromptTokens,
				"completionTokens": in.CompletionTokens,
				"note":             in.Note,
			},
		}
		capHit := g.recordSettlementOverrunsLocked(t, out, cb,
			PendingCall{CallID: "", RequestID: in.RequestID, SubtaskID: st.ID, Tool: "model.report", Reserved: reported},
			reported)
		if t.State == StateActive && activeOrExhausted(t) == StateExhausted {
			t.State = StateExhausted
			capHit = true
		}
		cb.Quota = t.QuotaView()
		cb.State = t.State
		cb.Version = t.Version
		cb.Pause = PauseEntryFor(t.ID, t.State)
		t.Callbacks = append(t.Callbacks, cb)
		t.RequestIndex[in.RequestID] = cb.ID

		reason := "usage_reported"
		if capHit {
			reason = "cap_reached"
		}
		out.Snapshots = append(out.Snapshots, buildSnapshot(t, reason, now))
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	return &cb, t, nil
}
