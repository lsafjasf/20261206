package coverage

import (
	"strings"

	"covergrid/internal/domain"
)

// Filter 描述覆盖矩阵查询的维度过滤与缺口过滤；零值不过滤。
type Filter struct {
	Language    domain.Language
	Task        domain.Task
	Risk        domain.RiskLevel
	GapOnly     bool
	LowConfOnly bool
	ChronicOnly bool
}

// CellView 是查询输出中的单个单元格视图，包含配额、置信度与校验记录。
type CellView struct {
	Cell           domain.CellKey       `json:"cell"`
	Quota          int                  `json:"quota"`
	EffectiveCount int                  `json:"effectiveCount"`
	CandidateCount int                  `json:"candidateCount"`
	Deficit        int                  `json:"deficit"`
	AvgConfidence  float64              `json:"avgConfidence"`
	LowConfidence  bool                 `json:"lowConfidence"`
	Gap            domain.GapStatus     `json:"gap"`
	ChronicRuns    int                  `json:"chronicRuns"`
	Checks         []domain.CheckResult `json:"checks"`
}

// QueryResult 是一次矩阵查询的输出，汇总与单元格并列，
// 让总样本数增长无法掩盖局部缺口。
type QueryResult struct {
	SchemaVersion string              `json:"schemaVersion"`
	RunID         string              `json:"runId"`
	GeneratedAt   string              `json:"generatedAt"`
	Filter        Filter              `json:"filter"`
	Totals        domain.MatrixTotals `json:"totals"`
	MatchedCells  int                 `json:"matchedCells"`
	Cells         []CellView          `json:"cells"`
}

// Query 在快照上执行维度过滤，始终保留每格的校验记录。
func Query(snap *domain.CoverageSnapshot, f Filter) *QueryResult {
	result := &QueryResult{
		SchemaVersion: snap.SchemaVersion,
		RunID:         snap.RunID,
		GeneratedAt:   snap.GeneratedAt.Format("2006-01-02T15:04:05Z07:00"),
		Filter:        f,
		Totals:        snap.Totals,
		Cells:         []CellView{},
	}
	for _, m := range snap.Cells {
		if !matches(m, f) {
			continue
		}
		result.Cells = append(result.Cells, CellView{
			Cell:           m.Cell,
			Quota:          m.Quota,
			EffectiveCount: m.EffectiveCount,
			CandidateCount: m.CandidateCount,
			Deficit:        m.Deficit,
			AvgConfidence:  m.AvgConfidence,
			LowConfidence:  m.LowConfidence,
			Gap:            m.Gap,
			ChronicRuns:    m.ChronicRuns,
			Checks:         m.Checks,
		})
	}
	result.MatchedCells = len(result.Cells)
	return result
}

func matches(m domain.CellMetrics, f Filter) bool {
	if f.Language != "" && m.Cell.Language != f.Language {
		return false
	}
	if f.Task != "" && m.Cell.Task != f.Task {
		return false
	}
	if f.Risk != "" && m.Cell.Risk != f.Risk {
		return false
	}
	if f.GapOnly && !m.IsGap() {
		return false
	}
	if f.LowConfOnly && !m.LowConfidence {
		return false
	}
	if f.ChronicOnly && m.Gap != domain.GapChronic {
		return false
	}
	return true
}

// ParseFilter 从 HTTP 查询参数构建过滤器，未知维度值返回 false。
func ParseFilter(q map[string]string) (Filter, bool) {
	f := Filter{
		Language:    domain.Language(strings.TrimSpace(q["language"])),
		Task:        domain.Task(strings.TrimSpace(q["task"])),
		Risk:        domain.RiskLevel(strings.TrimSpace(q["risk"])),
		GapOnly:     q["gapOnly"] == "true",
		LowConfOnly: q["lowConfOnly"] == "true",
		ChronicOnly: q["chronicOnly"] == "true",
	}
	if f.Language != "" && !knownLanguage(f.Language) {
		return f, false
	}
	if f.Task != "" && !knownTask(f.Task) {
		return f, false
	}
	if f.Risk != "" && !knownRisk(f.Risk) {
		return f, false
	}
	return f, true
}

func knownLanguage(v domain.Language) bool {
	for _, lang := range domain.Languages() {
		if lang == v {
			return true
		}
	}
	return false
}

func knownTask(v domain.Task) bool {
	for _, task := range domain.Tasks() {
		if task == v {
			return true
		}
	}
	return false
}

func knownRisk(v domain.RiskLevel) bool {
	for _, risk := range domain.RiskLevels() {
		if risk == v {
			return true
		}
	}
	return false
}
