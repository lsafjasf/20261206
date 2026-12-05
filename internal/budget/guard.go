package budget

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"sync/atomic"
	"time"
)

var timeNow = time.Now

const codeTaskNotPaused = "task_not_paused"

// APIError 是可映射到 HTTP 状态码的领域错误。
type APIError struct {
	Code    string         `json:"code"`
	Message string         `json:"message"`
	Status  int            `json:"-"`
	Details map[string]any `json:"details,omitempty"`
}

func (e *APIError) Error() string { return e.Code + ": " + e.Message }

func apiError(status int, code, message string) *APIError {
	return &APIError{Status: status, Code: code, Message: message}
}

// AsAPIError 尝试把错误转换为 *APIError。
func AsAPIError(err error) (*APIError, bool) {
	var ae *APIError
	if errors.As(err, &ae) {
		return ae, true
	}
	return nil, false
}

// Guard 是预算守卫：所有任务状态变更与工具调用都经由它串行落盘。
type Guard struct {
	store *Store
	tools ToolProvider
	now   func() time.Time
	seq   atomic.Int64
}

// NewGuard 创建守卫；tools 通常是本地 mock 供给器。
func NewGuard(store *Store, tools ToolProvider) *Guard {
	return &Guard{store: store, tools: tools, now: timeNow}
}

// Store 暴露底层存储（用于读取制品文件）。
func (g *Guard) Store() *Store { return g.store }

func (g *Guard) clock() time.Time {
	if g.now != nil {
		return g.now()
	}
	return timeNow()
}

func (g *Guard) nextSeq() int64 { return g.seq.Add(1) }

func (g *Guard) newCallID() string {
	return "call-" + strconv.FormatInt(g.clock().UnixNano(), 10) + "-" + strconv.FormatInt(g.nextSeq(), 10)
}

func (g *Guard) newRequestID(prefix string) string {
	return prefix + "-" + strconv.FormatInt(g.clock().UnixNano(), 10) + "-" + strconv.FormatInt(g.nextSeq(), 10)
}

func (g *Guard) newWaiverID() string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return "wav-" + hex.EncodeToString(b[:]) + "-" + strconv.FormatInt(g.nextSeq(), 10)
}

// CreateTaskInput 是创建预算任务的入参。
type CreateTaskInput struct {
	ID     string
	Name   string
	Limits Limits
}

// CreateTask 创建任务并写入首条预算快照（reason=created）。
func (g *Guard) CreateTask(in CreateTaskInput) (*Task, error) {
	if err := validateLimits(in.Limits); err != nil {
		return nil, err
	}
	now := g.clock()
	id := in.ID
	if id == "" {
		id = "task-" + strconv.FormatInt(now.UnixNano(), 10)
	}
	if in.Name == "" {
		in.Name = "预算任务 " + id
	}
	t := &Task{
		ID:        id,
		Name:      in.Name,
		State:     StateActive,
		Version:   1,
		CreatedAt: now,
		UpdatedAt: now,
		Limits:    in.Limits,
	}
	if err := g.store.CreateTask(t); err != nil {
		return nil, err
	}
	saved, _, err := g.store.UpdateTask(id, func(t *Task, out *Outbox) error {
		out.Snapshots = append(out.Snapshots, buildSnapshot(t, "created", g.clock()))
		return nil
	})
	if err != nil {
		return nil, err
	}
	return saved, nil
}

func validateLimits(l Limits) error {
	if l.MaxTokens < 0 || l.MaxDurationMS < 0 || l.MaxToolCalls < 0 {
		return apiError(400, CodeBadRequest, "预算上限不能为负数；0 表示该维度不设限")
	}
	return nil
}

// GetTask 读取任务最新状态。
func (g *Guard) GetTask(taskID string) (*Task, error) {
	t, err := g.store.LoadTask(taskID)
	if errors.Is(err, ErrNotFound) {
		return nil, apiError(404, CodeTaskNotFound, fmt.Sprintf("任务 %q 不存在", taskID))
	}
	return t, err
}

// ListTasks 列出全部任务。
func (g *Guard) ListTasks() ([]*Task, error) { return g.store.ListTasks() }

// CreateSubtask 在任务下新增一个子任务，子任务是用量累计的最小单位。
func (g *Guard) CreateSubtask(taskID, name string) (*Task, *Subtask, error) {
	var created *Subtask
	t, _, err := g.store.UpdateTask(taskID, func(t *Task, out *Outbox) error {
		if t.State == StateFinalized {
			return apiError(409, CodeTaskFinalized, "任务已收尾，不能再新增子任务")
		}
		t.NextSubtaskSeq++
		sid := fmt.Sprintf("st-%02d", t.NextSubtaskSeq)
		if name == "" {
			name = "子任务 " + sid
		}
		now := g.clock()
		st := &Subtask{
			ID: sid, Name: name, Status: "running", Phase: "normal",
			CreatedAt: now, UpdatedAt: now,
		}
		t.Subtasks = append(t.Subtasks, st)
		t.Version++
		out.Snapshots = append(out.Snapshots, buildSnapshot(t, "subtask_created", now))
		created = st
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	return t, created, nil
}

// PauseTask 通过暂停入口人工挂起任务；已暂停时幂等返回。
func (g *Guard) PauseTask(taskID, reason string) (*Task, error) {
	t, _, err := g.store.UpdateTask(taskID, func(t *Task, out *Outbox) error {
		if t.State == StateFinalized {
			return apiError(409, CodeTaskFinalized, "任务已收尾，无需暂停")
		}
		if t.State != StatePaused {
			now := g.clock()
			ts := now
			t.PrePauseState = t.State
			t.State = StatePaused
			t.PausedAt = &ts
			t.PauseReason = reason
			t.Version++
			out.Snapshots = append(out.Snapshots, buildSnapshot(t, "paused", now))
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return t, nil
}

// ResumeTask 解除暂停；若额度仍触顶则回到 exhausted（只允许收尾）。
func (g *Guard) ResumeTask(taskID, reason string) (*Task, error) {
	t, _, err := g.store.UpdateTask(taskID, func(t *Task, out *Outbox) error {
		if t.State != StatePaused {
			return apiError(409, codeTaskNotPaused, "任务当前不是 paused 状态，无需 resume")
		}
		now := g.clock()
		if t.PrePauseState != "" {
			t.State = t.PrePauseState
		} else {
			t.State = activeOrExhausted(t)
		}
		t.PausedAt = nil
		t.PauseReason = ""
		t.PrePauseState = ""
		t.Version++
		out.Snapshots = append(out.Snapshots, buildSnapshot(t, "resumed", now))
		return nil
	})
	if err != nil {
		return nil, err
	}
	return t, nil
}

// FinalizeTask 执行无副作用收尾：生成对账报告并进入终态。
// 任何状态下都允许调用（包括 exhausted/paused），这是上限后唯一的收尾入口。
func (g *Guard) FinalizeTask(taskID, note string) (*Task, error) {
	t, _, err := g.store.UpdateTask(taskID, func(t *Task, out *Outbox) error {
		if t.State == StateFinalized {
			return nil
		}
		now := g.clock()
		denied := 0
		for _, c := range t.Checks {
			if c.Decision == DecisionDenied {
				denied++
			}
		}
		report := &FinalReport{
			TaskID:        t.ID,
			FinalizedAt:   now,
			Note:          note,
			SubtaskCount:  len(t.Subtasks),
			Totals:        t.SettledUsage(),
			CheckCount:    len(t.Checks),
			DeniedCount:   denied,
			CallbackCount: len(t.Callbacks),
			OverrunCount:  g.store.countOverrunsLocked(t.ID),
			ApprovalCount: g.store.countApprovalsLocked(t.ID),
		}
		t.FinalReport = report
		ts := now
		t.FinalizedAt = &ts
		prev := t.State
		t.State = StateFinalized
		t.Version++
		t.NextCheckID++
		t.Checks = append(t.Checks, ValidationRecord{
			ID: t.NextCheckID, At: now, TaskID: t.ID,
			Tool: "system.finalize", Decision: DecisionAllowed,
			Reason:      "side_effect_free_finalization",
			Quota:       t.QuotaView(),
			StateBefore: prev, StateAfter: StateFinalized,
			Version: t.Version, Pause: PauseEntryFor(t.ID, StateFinalized),
		})
		out.Snapshots = append(out.Snapshots, buildSnapshot(t, "finalized", now))
		return nil
	})
	if err != nil {
		return nil, err
	}
	return t, nil
}

// TopUpInput 是人工追加预算请求；ExpectedVersion 必须绑定调用方看到的任务版本。
type TopUpInput struct {
	ExpectedVersion int64
	Add             Limits
	Approver        string
	Reason          string
}

// TopUp 追加预算上限。版本不匹配时不改动任务，只落一条 rejected 人工记录并返回 409。
func (g *Guard) TopUp(taskID string, in TopUpInput) (*Task, *Approval, error) {
	if err := validateLimits(in.Add); err != nil {
		return nil, nil, err
	}
	if in.Approver == "" {
		in.Approver = "operator"
	}
	t, out, err := g.store.UpdateTask(taskID, func(t *Task, out *Outbox) error {
		now := g.clock()
		appr := Approval{
			At: now, TaskID: taskID, Kind: ApprovalTopUp,
			Approver: in.Approver, Reason: in.Reason,
			ExpectedVersion: in.ExpectedVersion, ActualVersion: t.Version,
			Add: in.Add, Scope: "budget_topup",
		}
		if in.ExpectedVersion != t.Version {
			appr.Decision = "rejected"
			appr.BindingMatch = false
			out.Approvals = append(out.Approvals, appr)
			return nil
		}
		appr.Decision = "approved"
		appr.BindingMatch = true
		t.Limits.MaxTokens += in.Add.MaxTokens
		t.Limits.MaxDurationMS += in.Add.MaxDurationMS
		t.Limits.MaxToolCalls += in.Add.MaxToolCalls
		t.Version++
		appr.NewVersion = t.Version
		if t.State == StateExhausted {
			t.State = activeOrExhausted(t)
		}
		appr.StateAfter = t.State
		out.Approvals = append(out.Approvals, appr)
		out.Snapshots = append(out.Snapshots, buildSnapshot(t, "topup", now))
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	appr := out.Approvals[len(out.Approvals)-1]
	if !appr.BindingMatch {
		return t, &appr, apiError(409, CodeVersionConflict,
			fmt.Sprintf("追加预算绑定的任务版本 v%d 与当前 v%d 不一致；请刷新任务快照后基于最新版本重试",
				appr.ExpectedVersion, appr.ActualVersion),
		)
	}
	return t, &appr, nil
}

// ReleaseInput 是人工放行单个超额来源的请求，同样绑定任务版本。
type ReleaseInput struct {
	ExpectedVersion int64
	OverrunID       int64
	Approver        string
	Reason          string
}

// Release 为指定 overrun 创建一次性 waiver；智能体需用原 requestID 重试并携带 waiverId。
func (g *Guard) Release(taskID string, in ReleaseInput) (*Task, *Approval, *Waiver, error) {
	if in.Approver == "" {
		in.Approver = "operator"
	}
	overruns, err := g.store.ListOverruns(taskID)
	if err != nil {
		return nil, nil, nil, err
	}
	var target *OverrunSource
	for i := range overruns {
		if overruns[i].ID == in.OverrunID {
			target = &overruns[i]
			break
		}
	}
	if target == nil {
		return nil, nil, nil, apiError(404, "overrun_not_found",
			fmt.Sprintf("任务 %q 下找不到超额来源 #%d", taskID, in.OverrunID))
	}

	var waiver *Waiver
	t, out, err := g.store.UpdateTask(taskID, func(t *Task, out *Outbox) error {
		now := g.clock()
		appr := Approval{
			At: now, TaskID: taskID, Kind: ApprovalRelease,
			Approver: in.Approver, Reason: in.Reason,
			ExpectedVersion: in.ExpectedVersion, ActualVersion: t.Version,
			OverrunID: in.OverrunID, Scope: "one_shot",
		}
		if in.ExpectedVersion != t.Version {
			appr.Decision = "rejected"
			appr.BindingMatch = false
			out.Approvals = append(out.Approvals, appr)
			return nil
		}
		for i := range t.Waivers {
			if t.Waivers[i].OverrunID == in.OverrunID && !t.Waivers[i].Used {
				return apiError(409, "waiver_already_exists",
					fmt.Sprintf("超额来源 #%d 已有未使用的放行凭证 %s", in.OverrunID, t.Waivers[i].ID))
			}
		}
		w := &Waiver{
			ID: g.newWaiverID(), TaskID: taskID, OverrunID: in.OverrunID,
			SubtaskID: target.SubtaskID, Tool: target.Tool, RequestID: target.RequestID,
			CreatedAt: now,
		}
		t.Waivers = append(t.Waivers, *w)
		waiver = w
		appr.Decision = "approved"
		appr.BindingMatch = true
		appr.WaiverID = w.ID
		t.Version++
		appr.NewVersion = t.Version
		appr.StateAfter = t.State
		out.Approvals = append(out.Approvals, appr)
		out.Snapshots = append(out.Snapshots, buildSnapshot(t, "manual_release", now))
		return nil
	})
	if err != nil {
		return nil, nil, nil, err
	}
	appr := out.Approvals[len(out.Approvals)-1]
	if !appr.BindingMatch {
		return t, &appr, nil, apiError(409, CodeVersionConflict,
			fmt.Sprintf("人工放行绑定的任务版本 v%d 与当前 v%d 不一致；请刷新后重试",
				appr.ExpectedVersion, appr.ActualVersion))
	}
	return t, &appr, waiver, nil
}

// buildSnapshot 构造快照（ID 由 Store 追加时分配）。
func buildSnapshot(t *Task, reason string, at time.Time) BudgetSnapshot {
	subs := make([]SubtaskSummary, 0, len(t.Subtasks))
	for _, st := range t.Subtasks {
		subs = append(subs, SubtaskSummary{
			ID: st.ID, Name: st.Name, Phase: st.Phase,
			CallCount: st.CallCount, Usage: st.Usage,
		})
	}
	return BudgetSnapshot{
		At: at, TaskID: t.ID, Version: t.Version, Reason: reason,
		State: t.State, Quota: t.QuotaView(), Subtasks: subs,
	}
}

// activeOrExhausted 按「已结算 + 在途预留」是否触及任一上限决定状态。
func activeOrExhausted(t *Task) TaskState {
	q := t.QuotaView()
	if dimReached(t.Limits.MaxTokens, q.Remaining.Tokens) ||
		dimReached(t.Limits.MaxDurationMS, q.Remaining.DurationMS) ||
		dimReached(t.Limits.MaxToolCalls, q.Remaining.ToolCalls) {
		return StateExhausted
	}
	return StateActive
}

func dimReached(cap, remaining int64) bool {
	return cap > 0 && remaining == 0
}

// countOverrunsLocked 统计任务的超额来源条数；只能在 UpdateTask 事务内调用
// （调用链已持有 Store.mu），因此这里直接读文件而不再加锁。
func (s *Store) countOverrunsLocked(taskID string) int {
	var all []OverrunSource
	if err := readJSONArray(s.artifactPath("overruns"), &all); err != nil {
		return 0
	}
	n := 0
	for _, x := range all {
		if x.TaskID == taskID {
			n++
		}
	}
	return n
}

// countApprovalsLocked 统计任务的人工放行/追加预算条数。
func (s *Store) countApprovalsLocked(taskID string) int {
	var all []Approval
	if err := readJSONArray(s.artifactPath("approvals"), &all); err != nil {
		return 0
	}
	n := 0
	for _, x := range all {
		if x.TaskID == taskID {
			n++
		}
	}
	return n
}
