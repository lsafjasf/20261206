package mocktool

import (
	"math"
	"time"

	"budgetguard/internal/budget"
)

// Event 是演示时间线上的一个步骤。
type Event struct {
	Step   string    `json:"step"`
	OK     bool      `json:"ok"`
	At     time.Time `json:"at"`
	Detail string    `json:"detail,omitempty"`
	Code   string    `json:"code,omitempty"`
}

// VarianceRange 汇总「工具声明预估成本」与「mock 实际回传成本」的差异范围。
type VarianceRange struct {
	ToolCalls              int   `json:"toolCalls"`
	TokenEstimatedTotal    int64 `json:"tokenEstimatedTotal"`
	TokenActualTotal       int64 `json:"tokenActualTotal"`
	TokenDiffMin           int64 `json:"tokenDiffMin"`
	TokenDiffMax           int64 `json:"tokenDiffMax"`
	DurationEstimatedTotal int64 `json:"durationEstimatedMsTotal"`
	DurationActualTotal    int64 `json:"durationActualMsTotal"`
	DurationDiffMin        int64 `json:"durationDiffMinMs"`
	DurationDiffMax        int64 `json:"durationDiffMaxMs"`
	CallCountDiffMin       int64 `json:"callCountDiffMin"`
	CallCountDiffMax       int64 `json:"callCountDiffMax"`
}

// Reconciliation 是预算台账与本地 mock 地面真值的对账结果。
type Reconciliation struct {
	ToolCallbackCount        int              `json:"toolCallbackCount"`
	MockExecutionCount       int              `json:"mockExecutionCount"`
	LedgerTokens             int64            `json:"ledgerTokens"`
	MockTokens               int64            `json:"mockTokens"`
	TokensMatch              bool             `json:"tokensMatch"`
	LedgerDurationMS         int64            `json:"ledgerDurationMs"`
	MockDurationMS           int64            `json:"mockDurationMs"`
	DurationTotalDiffMS      int64            `json:"durationTotalDiffMs"`
	DurationPerCallDiffMin   int64            `json:"durationPerCallDiffMinMs"`
	DurationPerCallDiffMax   int64            `json:"durationPerCallDiffMaxMs"`
	DurationWithinTolerance  bool             `json:"durationWithinTolerance"`
	LedgerToolCalls          int64            `json:"ledgerToolCalls"`
	MockToolCalls            int64            `json:"mockToolCalls"`
	CallsMatch               bool             `json:"callsMatch"`
	DeniedMutatingAttempts   int              `json:"deniedMutatingAttempts"`
	PreventedEstimatedTokens int64            `json:"preventedEstimatedTokens"`
	Variance                 VarianceRange    `json:"variance"`
	OverrunKindCounts        map[string]int   `json:"overrunKindCounts"`
	OverrunExcessByKind      map[string]int64 `json:"overrunExcessByKind"`
}

// ScenarioReport 是端到端核对场景的完整报告（写入 scenario-report.json）。
type ScenarioReport struct {
	StartedAt      time.Time               `json:"startedAt"`
	FinishedAt     time.Time               `json:"finishedAt"`
	DataDir        string                  `json:"dataDir"`
	TaskID         string                  `json:"taskId"`
	Events         []Event                 `json:"events"`
	Assertions     map[string]bool         `json:"assertions"`
	AllPass        bool                    `json:"allPass"`
	Reconciliation Reconciliation          `json:"reconciliation"`
	OverrunSources []budget.OverrunSource  `json:"overrunSources"`
	Approvals      []budget.Approval       `json:"approvals"`
	Snapshots      []budget.BudgetSnapshot `json:"snapshots"`
	FinalReport    *budget.FinalReport     `json:"finalReport"`
}

// BuildReconciliation 把台账中的工具回传记录与 mock 执行日志逐条配对对账，
// 并计算预估 vs 实际的差异范围与超额来源分布。
func BuildReconciliation(t *budget.Task, execs []Execution, deniedMutating int, preventedTokens int64, overruns []budget.OverrunSource) Reconciliation {
	rec := Reconciliation{
		DeniedMutatingAttempts:   deniedMutating,
		PreventedEstimatedTokens: preventedTokens,
		OverrunKindCounts:        map[string]int{},
		OverrunExcessByKind:      map[string]int64{},
		DurationPerCallDiffMin:   math.MaxInt64,
		DurationPerCallDiffMax:   math.MinInt64,
		Variance: VarianceRange{TokenDiffMin: math.MaxInt64, TokenDiffMax: math.MinInt64,
			DurationDiffMin: math.MaxInt64, DurationDiffMax: math.MinInt64,
			CallCountDiffMin: math.MaxInt64, CallCountDiffMax: math.MinInt64},
	}

	var toolCallbacks []budget.CallbackRecord
	for _, cb := range t.Callbacks {
		if cb.Status == "succeeded" && cb.Tool != "model.report" {
			toolCallbacks = append(toolCallbacks, cb)
		}
	}
	rec.ToolCallbackCount = len(toolCallbacks)
	rec.MockExecutionCount = len(execs)

	for _, cb := range toolCallbacks {
		rec.LedgerTokens += cb.Actual.Tokens
		rec.LedgerDurationMS += cb.Actual.DurationMS
		rec.LedgerToolCalls += cb.Actual.ToolCalls

		v := rec.Variance
		v.ToolCalls++
		v.TokenEstimatedTotal += cb.Estimated.Tokens
		v.TokenActualTotal += cb.Actual.Tokens
		v.TokenDiffMin = min64(v.TokenDiffMin, cb.Diff.Tokens)
		v.TokenDiffMax = max64(v.TokenDiffMax, cb.Diff.Tokens)
		v.DurationEstimatedTotal += cb.Estimated.DurationMS
		v.DurationActualTotal += cb.Actual.DurationMS
		v.DurationDiffMin = min64(v.DurationDiffMin, cb.Diff.DurationMS)
		v.DurationDiffMax = max64(v.DurationDiffMax, cb.Diff.DurationMS)
		v.CallCountDiffMin = min64(v.CallCountDiffMin, cb.Diff.ToolCalls)
		v.CallCountDiffMax = max64(v.CallCountDiffMax, cb.Diff.ToolCalls)
		rec.Variance = v
	}

	for i, ex := range execs {
		rec.MockTokens += ex.Tokens
		rec.MockDurationMS += ex.DurationMS
		rec.MockToolCalls += ex.ToolCalls
		if i < len(toolCallbacks) {
			diff := toolCallbacks[i].Actual.DurationMS - ex.DurationMS
			rec.DurationPerCallDiffMin = min64(rec.DurationPerCallDiffMin, diff)
			rec.DurationPerCallDiffMax = max64(rec.DurationPerCallDiffMax, diff)
		}
	}

	if rec.Variance.ToolCalls == 0 {
		rec.Variance.TokenDiffMin, rec.Variance.TokenDiffMax = 0, 0
		rec.Variance.DurationDiffMin, rec.Variance.DurationDiffMax = 0, 0
		rec.Variance.CallCountDiffMin, rec.Variance.CallCountDiffMax = 0, 0
	}
	if rec.DurationPerCallDiffMin == math.MaxInt64 {
		rec.DurationPerCallDiffMin, rec.DurationPerCallDiffMax = 0, 0
	}
	rec.DurationTotalDiffMS = rec.LedgerDurationMS - rec.MockDurationMS
	rec.TokensMatch = rec.LedgerTokens == rec.MockTokens && rec.ToolCallbackCount == rec.MockExecutionCount
	rec.CallsMatch = rec.LedgerToolCalls == rec.MockToolCalls
	// 守卫计时包裹 mock 自测，总差值只应来自调度/计时开销，给 1s 宽松容差。
	rec.DurationWithinTolerance = abs64(rec.DurationTotalDiffMS) <= 1000 &&
		rec.DurationPerCallDiffMax <= 250 && rec.DurationPerCallDiffMin >= -50

	for _, o := range overruns {
		rec.OverrunKindCounts[o.Kind]++
		rec.OverrunExcessByKind[o.Kind] += o.Excess
	}
	return rec
}

func min64(a, b int64) int64 {
	if a < b {
		return a
	}
	return b
}

func max64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

func abs64(x int64) int64 {
	if x < 0 {
		return -x
	}
	return x
}
