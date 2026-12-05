// Package domain 定义评测覆盖矩阵的领域模型。
//
// 矩阵三个维度固定为「语言 × 任务 × 风险等级」，每个单元格独立维护
// 样本计数、配额、置信度与缺口状态；总样本数的增长永远不会抹掉局部缺口。
package domain

import "fmt"

// Language 是矩阵的语言维度。
type Language string

const (
	LangZH Language = "zh"
	LangEN Language = "en"
	LangJA Language = "ja"
	LangAR Language = "ar"
)

// Languages 返回全部语言维度，顺序即矩阵展示顺序。
func Languages() []Language {
	return []Language{LangZH, LangEN, LangJA, LangAR}
}

// Task 是矩阵的任务类型维度。
type Task string

const (
	TaskSummary   Task = "summary"
	TaskQA        Task = "qa"
	TaskTranslate Task = "translate"
	TaskClassify  Task = "classify"
)

// Tasks 返回全部任务维度。
func Tasks() []Task {
	return []Task{TaskSummary, TaskQA, TaskTranslate, TaskClassify}
}

// RiskLevel 是矩阵的风险等级维度。
type RiskLevel string

const (
	RiskLow      RiskLevel = "low"
	RiskMedium   RiskLevel = "medium"
	RiskHigh     RiskLevel = "high"
	RiskCritical RiskLevel = "critical"
)

// RiskLevels 返回全部风险等级，按风险从低到高排列。
func RiskLevels() []RiskLevel {
	return []RiskLevel{RiskLow, RiskMedium, RiskHigh, RiskCritical}
}

// SampleState 是候选样本的业务状态，与处理状态分开保留。
type SampleState string

const (
	StateIncluded SampleState = "included" // 纳入评测集
	StateExcluded SampleState = "excluded" // 评审后剔除
	StateHeld     SampleState = "held"     // 暂挂复核
)

// ProcessingStatus 是候选样本的处理状态。
type ProcessingStatus string

const (
	ProcProposed   ProcessingStatus = "proposed"
	ProcAccepted   ProcessingStatus = "accepted"
	ProcRejected   ProcessingStatus = "rejected"
	ProcQuarantine ProcessingStatus = "quarantined"
)

// CellKey 唯一定位矩阵中的一个单元格。
type CellKey struct {
	Language Language  `json:"language"`
	Task     Task      `json:"task"`
	Risk     RiskLevel `json:"risk"`
}

// String 返回稳定的单元格键字符串。
func (k CellKey) String() string {
	return string(k.Language) + "|" + string(k.Task) + "|" + string(k.Risk)
}

// Candidate 是本地 mock 产生的分层候选样本。
// runId 保留运行编号，state 与 processingStatus 是两个相互独立的状态字段。
type Candidate struct {
	ID               string           `json:"id"`
	RunID            string           `json:"runId"`
	Cell             CellKey          `json:"cell"`
	Source           string           `json:"source"`
	SourceChecksum   string           `json:"sourceChecksum"`
	State            SampleState      `json:"state"`
	ProcessingStatus ProcessingStatus `json:"processingStatus"`
	Confidence       float64          `json:"confidence"`
	GeneratedAt      string           `json:"generatedAt"`
}

// IsEffective 报告候选样本是否计入有效覆盖：
// 只有处理状态 accepted 且业务状态 included 的样本才算数，
// rejected/quarantined 或 excluded/held 都不能填补单元格缺口。
func (c Candidate) IsEffective() bool {
	return c.ProcessingStatus == ProcAccepted && c.State == StateIncluded
}

// GapStatus 是单元格在本轮分析中的缺口等级。
type GapStatus string

const (
	GapNone      GapStatus = "none"      // 达到配额且置信度达标
	GapLowConf   GapStatus = "low_conf"  // 数量达标但置信度不足
	GapUnderfill GapStatus = "underfill" // 有效样本低于配额
	GapEmpty     GapStatus = "empty"     // 没有任何有效样本
	GapChronic   GapStatus = "chronic"   // 连续多轮处于缺口状态
)

// CellMetrics 是一个单元格在一次运行中的完整指标与校验摘要。
type CellMetrics struct {
	Cell             CellKey       `json:"cell"`
	Quota            int           `json:"quota"`
	EffectiveCount   int           `json:"effectiveCount"`
	CandidateCount   int           `json:"candidateCount"`
	ExcludedCount    int           `json:"excludedCount"`
	HeldCount        int           `json:"heldCount"`
	RejectedCount    int           `json:"rejectedCount"`
	QuarantinedCount int           `json:"quarantinedCount"`
	AvgConfidence    float64       `json:"avgConfidence"`
	LowConfidence    bool          `json:"lowConfidence"`
	Deficit          int           `json:"deficit"`
	Gap              GapStatus     `json:"gap"`
	ChronicRuns      int           `json:"chronicRuns"`
	Checks           []CheckResult `json:"checks"`
}

// IsGap 报告单元格是否存在任何形式的局部缺口。
func (m CellMetrics) IsGap() bool {
	return m.Gap != GapNone
}

// MatrixTotals 是整轮矩阵的汇总数字；与单元格缺口并列展示，
// 避免总量增长掩盖局部缺口。
type MatrixTotals struct {
	Cells              int     `json:"cells"`
	GapCells           int     `json:"gapCells"`
	ChronicGapCells    int     `json:"chronicGapCells"`
	LowConfidenceCells int     `json:"lowConfidenceCells"`
	EmptyCells         int     `json:"emptyCells"`
	TotalCandidates    int     `json:"totalCandidates"`
	TotalEffective     int     `json:"totalEffective"`
	TotalExcluded      int     `json:"totalExcluded"`
	TotalHeld          int     `json:"totalHeld"`
	TotalRejected      int     `json:"rejectedCount"`
	TotalQuarantined   int     `json:"quarantinedCount"`
	OverallAvgConf     float64 `json:"overallAvgConfidence"`
}

// QuotaFor 返回风险等级对应的样本配额；风险越高配额越大。
func QuotaFor(risk RiskLevel) int {
	switch risk {
	case RiskLow:
		return 8
	case RiskMedium:
		return 12
	case RiskHigh:
		return 16
	case RiskCritical:
		return 20
	default:
		panic(fmt.Sprintf("domain: unknown risk level %q", risk))
	}
}

// AllCellKeys 按语言、任务、风险的固定顺序展开全部 64 个单元格。
func AllCellKeys() []CellKey {
	var keys []CellKey
	for _, lang := range Languages() {
		for _, task := range Tasks() {
			for _, risk := range RiskLevels() {
				keys = append(keys, CellKey{Language: lang, Task: task, Risk: risk})
			}
		}
	}
	return keys
}
