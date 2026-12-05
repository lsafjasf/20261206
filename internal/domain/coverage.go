package domain

import "time"

// SchemaVersion 是当前覆盖快照的结构版本。旧版本（不同 schema）的
// 结果不可直接比较，对照接口必须显式拒绝而不是静默计算。
const SchemaVersion = "covergrid/v2"

// CheckStatus 是单条校验记录的结论。
type CheckStatus string

const (
	CheckPass CheckStatus = "pass"
	CheckWarn CheckStatus = "warn"
	CheckFail CheckStatus = "fail"
)

// CheckResult 是单元格保留的一条校验记录。
type CheckResult struct {
	Name   string      `json:"name"`
	Status CheckStatus `json:"status"`
	Detail string      `json:"detail"`
}

// CoverageSnapshot 是一次运行的覆盖矩阵快照。
type CoverageSnapshot struct {
	SchemaVersion string        `json:"schemaVersion"`
	RunID         string        `json:"runId"`
	PrevRunID     string        `json:"prevRunId,omitempty"`
	GeneratedAt   time.Time     `json:"generatedAt"`
	DimensionDefs DimensionDefs `json:"dimensionDefs"`
	Cells         []CellMetrics `json:"cells"`
	Totals        MatrixTotals  `json:"totals"`
}

// DimensionDefs 记录矩阵三个维度的取值，供消费方离线核对。
type DimensionDefs struct {
	Languages []Language  `json:"languages"`
	Tasks     []Task      `json:"tasks"`
	Risks     []RiskLevel `json:"risks"`
}

// CellDelta 是同一单元格在两次快照之间的变化量。
type CellDelta struct {
	Cell            CellKey   `json:"cell"`
	PreviousGap     GapStatus `json:"previousGap"`
	CurrentGap      GapStatus `json:"currentGap"`
	EffectiveDelta  int       `json:"effectiveDelta"`
	ConfidenceDelta float64   `json:"confidenceDelta"`
	GapOpened       bool      `json:"gapOpened"`
	GapClosed       bool      `json:"gapClosed"`
	StillGap        bool      `json:"stillGap"`
}

// ComparisonReport 是同版本两次快照的对照结果。
type ComparisonReport struct {
	SchemaVersion       string      `json:"schemaVersion"`
	BaseRunID           string      `json:"baseRunId"`
	TargetRunID         string      `json:"targetRunId"`
	ComparedAt          time.Time   `json:"comparedAt"`
	TotalEffectiveDelta int         `json:"totalEffectiveDelta"`
	GapsOpened          []CellDelta `json:"gapsOpened"`
	GapsClosed          []CellDelta `json:"gapsClosed"`
	PersistentGaps      []CellDelta `json:"persistentGaps"`
	AllDeltas           []CellDelta `json:"allDeltas"`
}

// SamplingTask 是下一轮采样计划中针对单个缺口单元格的任务。
type SamplingTask struct {
	Cell             CellKey   `json:"cell"`
	Reason           GapStatus `json:"reason"`
	Priority         int       `json:"priority"` // 1 最高
	CurrentEffective int       `json:"currentEffective"`
	Quota            int       `json:"quota"`
	RequestedCount   int       `json:"requestedCount"`
	ChronicRuns      int       `json:"chronicRuns"`
}

// SamplingPlan 是下一轮分层采样计划。
type SamplingPlan struct {
	SchemaVersion string         `json:"schemaVersion"`
	RunID         string         `json:"runId"`
	NextRunID     string         `json:"nextRunId"`
	GeneratedAt   time.Time      `json:"generatedAt"`
	Tasks         []SamplingTask `json:"tasks"`
	TotalToSample int            `json:"totalToSample"`
}

// SourceInfo 描述一个候选样本来源。
type SourceInfo struct {
	URI        string  `json:"uri"`
	Kind       string  `json:"kind"`
	Candidates int     `json:"candidates"`
	Effective  int     `json:"effective"`
	AvgConf    float64 `json:"avgConfidence"`
	Checksum   string  `json:"checksum"`
}

// SourceReport 汇总本轮全部来源与校验情况。
type SourceReport struct {
	SchemaVersion string        `json:"schemaVersion"`
	RunID         string        `json:"runId"`
	GeneratedAt   time.Time     `json:"generatedAt"`
	Sources       []SourceInfo  `json:"sources"`
	Checks        []CheckResult `json:"checks"`
}

// ArtifactKind 标识投递到 JSON 文件的产物类型。
type ArtifactKind string

const (
	ArtifactSnapshot ArtifactKind = "coverage_snapshot"
	ArtifactSources  ArtifactKind = "source_report"
	ArtifactPlan     ArtifactKind = "sampling_plan"
)

// DeliveryStatus 是产物投递结果。
type DeliveryStatus string

const (
	DeliveryDelivered DeliveryStatus = "delivered"
	DeliveryDenied    DeliveryStatus = "permission_denied"
	DeliveryFailed    DeliveryStatus = "failed"
)

// DeliveryRecord 保留一次按权限投递 JSON 文件的审计记录。
type DeliveryRecord struct {
	Kind        ArtifactKind   `json:"kind"`
	RunID       string         `json:"runId"`
	Path        string         `json:"path"`
	Role        string         `json:"role"`
	Status      DeliveryStatus `json:"status"`
	Reason      string         `json:"reason,omitempty"`
	FileMode    string         `json:"fileMode,omitempty"`
	Bytes       int            `json:"bytes,omitempty"`
	DeliveredAt time.Time      `json:"deliveredAt"`
}
