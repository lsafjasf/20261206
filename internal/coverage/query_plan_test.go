package coverage

import (
	"testing"

	"covergrid/internal/domain"
)

func TestQueryFiltersAndKeepsChecks(t *testing.T) {
	snap := NewAnalyzer(nil).Build(domain.Run{RunID: "run-0001"})

	full := Query(snap, Filter{})
	if full.MatchedCells != 64 {
		t.Fatalf("full matrix = %d cells, want 64", full.MatchedCells)
	}
	for _, cell := range full.Cells {
		if len(cell.Checks) == 0 {
			t.Fatalf("cell %s lost verification records", cell.Cell)
		}
	}

	gapOnly := Query(snap, Filter{GapOnly: true})
	if gapOnly.MatchedCells != snap.Totals.GapCells {
		t.Fatalf("gapOnly = %d, want %d", gapOnly.MatchedCells, snap.Totals.GapCells)
	}

	arCritical := Query(snap, Filter{Language: domain.LangAR, Risk: domain.RiskCritical})
	if arCritical.MatchedCells != len(domain.Tasks()) {
		t.Fatalf("ar/critical slice = %d cells", arCritical.MatchedCells)
	}
	for _, cell := range arCritical.Cells {
		if cell.Cell.Language != domain.LangAR || cell.Cell.Risk != domain.RiskCritical {
			t.Fatalf("filter leaked cell %+v", cell.Cell)
		}
	}

	if _, ok := ParseFilter(map[string]string{"language": "klingon"}); ok {
		t.Fatalf("unknown language must be rejected")
	}
	if _, ok := ParseFilter(map[string]string{"risk": "low", "gapOnly": "true"}); !ok {
		t.Fatalf("valid filter should parse")
	}
}

func TestBuildPlanPrioritizesChronicAndRisk(t *testing.T) {
	key := domain.CellKey{Language: domain.LangAR, Task: domain.TaskQA, Risk: domain.RiskCritical}
	var history []*domain.CoverageSnapshot
	analyzer := NewAnalyzer(nil)
	var snap *domain.CoverageSnapshot
	for n := 1; n <= ChronicThreshold; n++ {
		snap = analyzer.Build(domain.Run{RunID: idOf(n)})
		history = append(history, snap)
		analyzer = NewAnalyzer(history)
	}

	plan := BuildPlan(snap, idOf(4))
	if len(plan.Tasks) == 0 {
		t.Fatalf("plan has no tasks despite gaps")
	}
	top := plan.Tasks[0]
	if top.Priority != 1 || top.Reason != domain.GapChronic || top.Cell.Risk != domain.RiskCritical {
		t.Fatalf("top task = %+v, want a chronic critical cell", top)
	}
	if top.RequestedCount != domain.QuotaFor(top.Cell.Risk) {
		t.Fatalf("empty chronic cell should request full quota, got %d", top.RequestedCount)
	}
	keys := map[domain.CellKey]bool{}
	for _, task := range plan.Tasks {
		keys[task.Cell] = true
	}
	if !keys[key] {
		t.Fatalf("chronic cell %s missing from plan", key)
	}

	total := 0
	for _, task := range plan.Tasks {
		total += task.RequestedCount
	}
	if total != plan.TotalToSample {
		t.Fatalf("plan total %d != sum %d", plan.TotalToSample, total)
	}
	if plan.NextRunID != "run-0004" {
		t.Fatalf("next run id = %s", plan.NextRunID)
	}
}

func TestBuildPlanLowConfidenceRequestsResampling(t *testing.T) {
	key := domain.CellKey{Language: domain.LangEN, Task: domain.TaskClassify, Risk: domain.RiskMedium}
	cands := effectiveBatch("run-0001", key, domain.QuotaFor(key.Risk), 0.4)
	snap := NewAnalyzer(nil).Build(domain.Run{RunID: "run-0001", Candidates: cands})

	plan := BuildPlan(snap, "run-0002")
	var task *domain.SamplingTask
	for i := range plan.Tasks {
		if plan.Tasks[i].Cell == key {
			task = &plan.Tasks[i]
		}
	}
	if task == nil {
		t.Fatalf("low-confidence cell missing from plan")
	}
	if task.Reason != domain.GapLowConf || task.RequestedCount == 0 {
		t.Fatalf("low-conf task = %+v", task)
	}
}
