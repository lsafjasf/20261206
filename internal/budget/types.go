// Package budget 实现按子任务累计 Token / 时间 / 工具次数的预算守卫。
//
// 核心立场：预算校验是服务边界上的强制闸门，而不是给智能体的建议。
// 所有工具调用都必须经过 Guard.Admit/Invoke；达到上限后状态进入
// exhausted，只允许声明为无副作用的收尾动作；人工追加预算必须携带
// 与当前任务版本一致的 expectedVersion，否则拒绝并留痕。
package budget

import (
	"context"
	"time"
)

// TaskState 是任务级生命周期状态。
type TaskState string

const (
	// StateActive 正常受理工具调用与用量回传。
	StateActive TaskState = "active"
	// StatePaused 人工通过暂停入口挂起；任何工具调用都被拒绝。
	StatePaused TaskState = "paused"
	// StateExhausted 触及预算上限；仅允许无副作用收尾（read_only/finalize）。
	StateExhausted TaskState = "exhausted"
	// StateFinalized 已完成无副作用收尾，终态，拒绝一切新动作。
	StateFinalized TaskState = "finalized"
)

// SideEffect 描述工具的副作用等级，是上限后放行策略的唯一依据。
type SideEffect string

const (
	SideEffectNone     SideEffect = "none"     // 只读/幂等/收尾，无外部副作用
	SideEffectMutating SideEffect = "mutating" // 会产生外部写入或高成本消耗
)

// Decision 是校验记录的裁决结果。
const (
	DecisionAllowed = "allowed"
	DecisionDenied  = "denied"
)

// 拒绝码，同时作为 HTTP 错误码与超额来源的 code。
const (
	CodeTaskNotFound     = "task_not_found"
	CodeTaskFinalized    = "task_finalized"
	CodeTaskPaused       = "task_paused"
	CodeTokenExceeded    = "token_budget_exceeded"
	CodeDurationExceeded = "duration_budget_exceeded"
	CodeCallsExceeded    = "tool_calls_budget_exceeded"
	CodeFinalizationOnly = "finalization_only"
	CodeVersionConflict  = "version_conflict"
	CodeWaiverInvalid    = "waiver_invalid"
	CodeUnknownTool      = "unknown_tool"
	CodeBadRequest       = "bad_request"
)

// 超额来源类型，写入 overruns.json。
const (
	OverrunBudgetDenial    = "budget_denial"    // active 下按预估成本校验被拒
	OverrunBypassAttempt   = "bypass_attempt"   // 上限后智能体仍调用高成本工具
	OverrunActualOvershoot = "actual_overshoot" // 实际回传超过上限（预估偏差）
	OverrunWaiverOvershoot = "waiver_overshoot" // 人工放行单次调用后的超额
)

// 人工记录类型，写入 approvals.json。
const (
	ApprovalTopUp   = "topup"   // 人工追加预算
	ApprovalRelease = "release" // 人工放行单个超额来源
)

// Limits 是三维预算上限；0 表示该维度不设限。
type Limits struct {
	MaxTokens     int64 `json:"maxTokens"`
	MaxDurationMS int64 `json:"maxDurationMs"`
	MaxToolCalls  int64 `json:"maxToolCalls"`
}

// Usage 是三维用量累计值。
type Usage struct {
	Tokens     int64 `json:"tokens"`
	DurationMS int64 `json:"durationMs"`
	ToolCalls  int64 `json:"toolCalls"`
}

// Add 返回 u+o。
func (u Usage) Add(o Usage) Usage {
	return Usage{
		Tokens:     u.Tokens + o.Tokens,
		DurationMS: u.DurationMS + o.DurationMS,
		ToolCalls:  u.ToolCalls + o.ToolCalls,
	}
}

// Sub 返回 u-o（用于结算时释放预留），不会产生负值。
func (u Usage) Sub(o Usage) Usage {
	clamp := func(a, b int64) int64 {
		if a < b {
			return 0
		}
		return a - b
	}
	return Usage{
		Tokens:     clamp(u.Tokens, o.Tokens),
		DurationMS: clamp(u.DurationMS, o.DurationMS),
		ToolCalls:  clamp(u.ToolCalls, o.ToolCalls),
	}
}

// ToolSpec 是守卫在事前校验时使用的工具声明（由本地 mock 提供）。
type ToolSpec struct {
	Name               string     `json:"name"`
	Description        string     `json:"description,omitempty"`
	SideEffect         SideEffect `json:"sideEffect"`
	EstimatedTokens    int64      `json:"estimatedTokens"`
	EstimatedDuration  int64      `json:"estimatedDurationMs"`
	EstimatedToolCalls int64      `json:"estimatedToolCalls"`
	Slow               bool       `json:"slow,omitempty"`
}

// Estimate 返回该工具一次调用的预估用量；工具次数缺省为 1。
func (s ToolSpec) Estimate() Usage {
	calls := s.EstimatedToolCalls
	if calls == 0 {
		calls = 1
	}
	return Usage{
		Tokens:     s.EstimatedTokens,
		DurationMS: s.EstimatedDuration,
		ToolCalls:  calls,
	}
}

// ToolOutput 是 mock 工具真实执行后的回传结果。
type ToolOutput struct {
	Tokens     int64          `json:"tokens"`
	DurationMS int64          `json:"durationMs,omitempty"` // mock 自测耗时（对账参考）
	ToolCalls  int64          `json:"toolCalls"`
	Output     map[string]any `json:"output,omitempty"`
}

// ToolProvider 是本地 mock 工具供给接口；Guard 只依赖该接口。
type ToolProvider interface {
	Spec(name string) (ToolSpec, bool)
	Invoke(ctx context.Context, name string, args map[string]any) (ToolOutput, error)
}

// CatalogProvider 由支持目录列举的 mock 实现。
type CatalogProvider interface {
	ToolProvider
	Catalog() []ToolSpec
}

// QuotaView 是某一时刻的额度视图：上限、已结算、在途预留与剩余。
type QuotaView struct {
	Limits    Limits `json:"limits"`
	Settled   Usage  `json:"settled"`
	Reserved  Usage  `json:"reserved"`
	Remaining Usage  `json:"remaining"`
}

// PauseEntry 是回传给智能体/调用方的暂停入口描述。
type PauseEntry struct {
	Available  bool   `json:"available"`
	Method     string `json:"method"`
	Path       string `json:"path"`
	ResumePath string `json:"resumePath"`
	Paused     bool   `json:"paused"`
}

// Subtask 是预算累计的最小单位。
type Subtask struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Status    string    `json:"status"`
	Phase     string    `json:"phase"` // normal | finalization
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
	Usage     Usage     `json:"usage"`    // 已结算累计
	Reserved  Usage     `json:"reserved"` // 已受理未结算的在途预留
	CallCount int       `json:"callCount"`
}

// PendingCall 表示已通过校验、正在 mock 中执行的调用及其预留。
type PendingCall struct {
	CallID    string    `json:"callId"`
	RequestID string    `json:"requestId"`
	SubtaskID string    `json:"subtaskId"`
	Tool      string    `json:"tool"`
	Phase     string    `json:"phase"`
	WaiverID  string    `json:"waiverId,omitempty"`
	Reserved  Usage     `json:"reserved"`
	CreatedAt time.Time `json:"createdAt"`
}

// ValidationRecord 是一次预算校验（含被拒绝）的留存记录。
type ValidationRecord struct {
	ID          int64      `json:"id"`
	At          time.Time  `json:"at"`
	TaskID      string     `json:"taskId"`
	SubtaskID   string     `json:"subtaskId,omitempty"`
	RequestID   string     `json:"requestId,omitempty"`
	CallID      string     `json:"callId,omitempty"`
	Tool        string     `json:"tool,omitempty"`
	Decision    string     `json:"decision"`
	Code        string     `json:"code,omitempty"`
	Reason      string     `json:"reason,omitempty"`
	Dimension   string     `json:"dimension,omitempty"`
	Estimated   Usage      `json:"estimated"`
	Quota       QuotaView  `json:"quota"`
	StateBefore TaskState  `json:"stateBefore"`
	StateAfter  TaskState  `json:"stateAfter"`
	Version     int64      `json:"version"`
	WaiverID    string     `json:"waiverId,omitempty"`
	Pause       PauseEntry `json:"pause"`
}

// CallbackRecord 是工具执行/用量回传的留存记录，携带结算后剩余额度与暂停入口。
type CallbackRecord struct {
	ID        int64          `json:"id"`
	CheckID   int64          `json:"checkId"`
	At        time.Time      `json:"at"`
	TaskID    string         `json:"taskId"`
	SubtaskID string         `json:"subtaskId"`
	RequestID string         `json:"requestId"`
	CallID    string         `json:"callId"`
	Tool      string         `json:"tool"`
	Status    string         `json:"status"` // succeeded | failed
	Duplicate bool           `json:"duplicate,omitempty"`
	Phase     string         `json:"phase"`
	Estimated Usage          `json:"estimated"`
	Actual    Usage          `json:"actual"`
	Diff      Usage          `json:"diff"`
	Quota     QuotaView      `json:"quota"`
	State     TaskState      `json:"state"`
	Version   int64          `json:"version"`
	WaiverID  string         `json:"waiverId,omitempty"`
	Pause     PauseEntry     `json:"pause"`
	Result    map[string]any `json:"result,omitempty"`
	Error     string         `json:"error,omitempty"`
}

// BudgetSnapshot 是某一时刻的预算快照，追加写入 snapshots.json。
type BudgetSnapshot struct {
	ID       int64            `json:"id"`
	At       time.Time        `json:"at"`
	TaskID   string           `json:"taskId"`
	Version  int64            `json:"version"`
	Reason   string           `json:"reason"`
	State    TaskState        `json:"state"`
	Quota    QuotaView        `json:"quota"`
	Subtasks []SubtaskSummary `json:"subtasks"`
}

// SubtaskSummary 是快照中的子任务累计摘要。
type SubtaskSummary struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Phase     string `json:"phase"`
	CallCount int    `json:"callCount"`
	Usage     Usage  `json:"usage"`
}

// OverrunSource 记录一笔超额来源（被拒尝试或实际/放行超额），写入 overruns.json。
type OverrunSource struct {
	ID             int64          `json:"id"`
	At             time.Time      `json:"at"`
	TaskID         string         `json:"taskId"`
	Version        int64          `json:"version"`
	SubtaskID      string         `json:"subtaskId,omitempty"`
	RequestID      string         `json:"requestId,omitempty"`
	CallID         string         `json:"callId,omitempty"`
	Tool           string         `json:"tool,omitempty"`
	Kind           string         `json:"kind"`
	Code           string         `json:"code"`
	Dimension      string         `json:"dimension,omitempty"`
	Cap            int64          `json:"cap,omitempty"`
	Committed      int64          `json:"committed,omitempty"`
	Requested      int64          `json:"requested,omitempty"`
	Actual         int64          `json:"actual,omitempty"`
	Excess         int64          `json:"excess"`
	SideEffect     SideEffect     `json:"sideEffect,omitempty"`
	RelatedCheckID int64          `json:"relatedCheckId,omitempty"`
	Detail         map[string]any `json:"detail,omitempty"`
}

// Approval 是人工追加预算/人工放行的留痕，写入 approvals.json；
// ExpectedVersion/ActualVersion/BindingMatch 体现「追加预算绑定任务版本」。
type Approval struct {
	ID              int64     `json:"id"`
	At              time.Time `json:"at"`
	TaskID          string    `json:"taskId"`
	Kind            string    `json:"kind"`
	Decision        string    `json:"decision"` // approved | rejected
	Approver        string    `json:"approver"`
	Reason          string    `json:"reason"`
	ExpectedVersion int64     `json:"expectedVersion"`
	ActualVersion   int64     `json:"actualVersion"`
	BindingMatch    bool      `json:"bindingMatch"`
	Add             Limits    `json:"add,omitempty"`
	WaiverID        string    `json:"waiverId,omitempty"`
	OverrunID       int64     `json:"overrunId,omitempty"`
	Scope           string    `json:"scope,omitempty"`
	NewVersion      int64     `json:"newVersion,omitempty"`
	StateAfter      TaskState `json:"stateAfter,omitempty"`
}

// Waiver 是针对某笔超额来源的一次性人工放行凭证。
type Waiver struct {
	ID         string    `json:"id"`
	ApprovalID int64     `json:"approvalId"`
	TaskID     string    `json:"taskId"`
	OverrunID  int64     `json:"overrunId"`
	SubtaskID  string    `json:"subtaskId"`
	Tool       string    `json:"tool"`
	RequestID  string    `json:"requestId"`
	Used       bool      `json:"used"`
	CreatedAt  time.Time `json:"createdAt"`
}

// FinalReport 是无副作用收尾时生成的对账报告。
type FinalReport struct {
	TaskID        string    `json:"taskId"`
	FinalizedAt   time.Time `json:"finalizedAt"`
	Note          string    `json:"note,omitempty"`
	SubtaskCount  int       `json:"subtaskCount"`
	Totals        Usage     `json:"totals"`
	CheckCount    int       `json:"checkCount"`
	DeniedCount   int       `json:"deniedCount"`
	CallbackCount int       `json:"callbackCount"`
	OverrunCount  int       `json:"overrunCount"`
	ApprovalCount int       `json:"approvalCount"`
}

// Task 是单个预算任务的完整可持久化状态。
type Task struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	State     TaskState `json:"state"`
	Version   int64     `json:"version"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
	Limits    Limits    `json:"limits"`

	Subtasks []*Subtask `json:"subtasks"`

	Checks    []ValidationRecord `json:"checks,omitempty"`
	Callbacks []CallbackRecord   `json:"callbacks,omitempty"`
	Pending   []PendingCall      `json:"pending,omitempty"`
	Waivers   []Waiver           `json:"waivers,omitempty"`

	// RequestIndex 幂等去重：requestID -> CallbackRecord.ID。
	RequestIndex map[string]int64 `json:"requestIndex,omitempty"`

	NextCheckID    int64 `json:"nextCheckId"`
	NextCallbackID int64 `json:"nextCallbackId"`
	NextSubtaskSeq int   `json:"nextSubtaskSeq"`

	PausedAt    *time.Time `json:"pausedAt,omitempty"`
	PauseReason string     `json:"pauseReason,omitempty"`
	// PrePauseState 记录人工暂停前的预算状态；resume 时恢复，
	// 保证 exhausted 闸门不会因暂停/恢复而被静默解除（只有追加预算能解除）。
	PrePauseState TaskState    `json:"prePauseState,omitempty"`
	FinalizedAt   *time.Time   `json:"finalizedAt,omitempty"`
	FinalReport   *FinalReport `json:"finalReport,omitempty"`
}

// SettledUsage 汇总所有子任务已结算用量。
func (t *Task) SettledUsage() Usage {
	var total Usage
	for _, st := range t.Subtasks {
		total = total.Add(st.Usage)
	}
	return total
}

// ReservedUsage 汇总所有子任务在途预留。
func (t *Task) ReservedUsage() Usage {
	var total Usage
	for _, st := range t.Subtasks {
		total = total.Add(st.Reserved)
	}
	return total
}

// QuotaView 计算当前额度视图；remaining 基于「已结算 + 在途预留」。
func (t *Task) QuotaView() QuotaView {
	settled := t.SettledUsage()
	reserved := t.ReservedUsage()
	committed := settled.Add(reserved)
	rem := Usage{
		Tokens:     remain(t.Limits.MaxTokens, committed.Tokens),
		DurationMS: remain(t.Limits.MaxDurationMS, committed.DurationMS),
		ToolCalls:  remain(t.Limits.MaxToolCalls, committed.ToolCalls),
	}
	return QuotaView{Limits: t.Limits, Settled: settled, Reserved: reserved, Remaining: rem}
}

func remain(cap, used int64) int64 {
	if cap == 0 {
		// cap == 0 表示该维度不设限，remaining 用 -1 表达「无限」。
		return -1
	}
	if used >= cap {
		return 0
	}
	return cap - used
}

// PauseEntryFor 构造当前任务的暂停入口描述（路径由 API 层按任务 ID 填充）。
func PauseEntryFor(taskID string, state TaskState) PauseEntry {
	return PauseEntry{
		Available:  state != StateFinalized,
		Method:     "POST",
		Path:       "/api/v1/tasks/" + taskID + "/pause",
		ResumePath: "/api/v1/tasks/" + taskID + "/resume",
		Paused:     state == StatePaused,
	}
}
