package domain

import "time"

// 样本运行状态。excluded 明确区别于 passed，跳过绝不记为通过。
const (
	StatusPassed     = "passed"
	StatusFailed     = "failed"
	StatusAuthDenied = "auth_denied"
	StatusExcluded   = "excluded"
	StatusErrored    = "errored"
)

// PermissionEvidence 记录每次 mock 调用的权限校验证据。
type PermissionEvidence struct {
	TokenRole   string   `json:"tokenRole"`
	TokenScopes []string `json:"tokenScopes"`
	Authorized  bool     `json:"authorized"`
	HTTPStatus  int      `json:"httpStatus"`
	Code        string   `json:"code,omitempty"`
	Message     string   `json:"message,omitempty"`
}

// Snapshot 是一个样本在某阶段的响应快照与差异信息。
type Snapshot struct {
	SampleID        string             `json:"sampleId"`
	BeforeStatus    int                `json:"beforeStatus"`
	AfterStatus     int                `json:"afterStatus"`
	BeforeBody      map[string]any     `json:"beforeBody"`
	AfterBody       map[string]any     `json:"afterBody"`
	AllDiffPaths    []string           `json:"allDiffPaths"`
	UnexpectedDiffs []string           `json:"unexpectedDiffs"`
	Permission      PermissionEvidence `json:"permission"`
}

// RunRecord 是带运行证据的单样本回传记录，含入选原因。
type RunRecord struct {
	SampleID    string          `json:"sampleId"`
	Category    string          `json:"category"`
	Security    bool            `json:"security"`
	Status      string          `json:"status"`
	Ran         bool            `json:"ran"`
	Skipped     bool            `json:"skipped"`
	Selection   SelectionReason `json:"selectionReason"`
	Snapshot    *Snapshot       `json:"snapshot,omitempty"`
	Exclusion   *Exclusion      `json:"exclusion,omitempty"`
	FailureNote string          `json:"failureNote,omitempty"`
	StartedAt   time.Time       `json:"startedAt"`
	FinishedAt  time.Time       `json:"finishedAt"`
}

// Confidence 是子集回归的置信度结论，仅在校验通过后有效。
type Confidence struct {
	Score            int      `json:"score"`
	Level            string   `json:"level"`
	SecurityCoverage float64  `json:"securityCoverage"`
	RunCoverage      float64  `json:"runCoverage"`
	PassRate         float64  `json:"passRate"`
	HistoryCoverage  float64  `json:"historyCoverage"`
	Gates            []string `json:"gates"`
	GatePassed       bool     `json:"gatePassed"`
}

// ValidationReport 汇总落盘前必须满足的硬性校验项。
type ValidationReport struct {
	Passed bool     `json:"passed"`
	Checks []Check  `json:"checks"`
	Errors []string `json:"errors"`
}

// Check 是一条可机读的校验项。
type Check struct {
	Name   string `json:"name"`
	Passed bool   `json:"passed"`
	Detail string `json:"detail"`
}

// RunReport 是一次完整回归运行的汇总。
type RunReport struct {
	ChangeID    string           `json:"changeId"`
	Kind        string           `json:"kind"`
	GeneratedAt time.Time        `json:"generatedAt"`
	Selection   *SelectionResult `json:"selection"`
	Records     []RunRecord      `json:"records"`
	Snapshots   []Snapshot       `json:"snapshots"`
	Validation  ValidationReport `json:"validation"`
	Confidence  Confidence       `json:"confidence"`
	TokenUsed   string           `json:"tokenUsed"`
}
