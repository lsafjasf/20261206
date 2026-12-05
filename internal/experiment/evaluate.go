package experiment

import (
	"fmt"

	"abquality/internal/stats"
)

// Evaluate computes the multi-metric comparison for the current epoch and
// stores a verifiable receipt. A winner is only declared when every metric
// has reached its fixed per-group sample size; otherwise the experiment must
// keep running (no early victory from short-term fluctuations).
func (e *Engine) Evaluate(id string) (*Receipt, error) {
	st, err := e.repo.Load(id)
	if err != nil {
		return nil, err
	}
	if st.Status != StatusRunning {
		return nil, ErrExperimentStopped
	}

	metricCount := len(st.Spec.Metrics)
	results := make([]MetricResult, 0, metricCount)
	allSufficient := true
	primaryFavorable := false
	primaryCount := 0
	guardrailRegressed := false

	current := currentObservations(st)
	for _, spec := range st.Spec.Metrics {
		controlVals, treatVals := metricValues(spec, current)
		cSum, tSum := stats.Summarize(controlVals), stats.Summarize(treatVals)
		sufficient := cSum.N >= spec.RequiredPerGroup && tSum.N >= spec.RequiredPerGroup
		if !sufficient {
			allSufficient = false
		}
		adjusted := stats.AdjustedAlpha(spec.Alpha, metricCount)
		ci := stats.DifferenceCI(cSum, tSum, adjusted)
		significant := ci.Lower > 0 || ci.Upper < 0
		favorable := isFavorable(spec.Type, ci)
		if spec.Primary {
			primaryCount++
			if significant && favorable {
				primaryFavorable = true
			}
		}
		// A guardrail metric regresses when its CI is fully on the wrong side.
		if significant && !favorable {
			guardrailRegressed = true
		}
		results = append(results, MetricResult{
			Name:             spec.Name,
			Type:             spec.Type,
			RequiredPerGroup: spec.RequiredPerGroup,
			ControlN:         cSum.N,
			TreatmentN:       tSum.N,
			SampleSufficient: sufficient,
			ControlMean:      cSum.Mean,
			TreatmentMean:    tSum.Mean,
			Alpha:            spec.Alpha,
			AdjustedAlpha:    adjusted,
			PointDelta:       ci.Point,
			CILower:          ci.Lower,
			CIUpper:          ci.Upper,
			Significant:      significant,
			Favorable:        favorable,
			Verdict:          verdictText(sufficient, significant, favorable),
		})
	}

	receipt := &Receipt{
		ID:                newID("rcpt"),
		ExperimentID:      st.Spec.ID,
		Epoch:             st.Epoch,
		EvaluatedAt:       e.now(),
		SampleVersion:     st.Spec.SampleVersion,
		ModelVersion:      st.Spec.ModelVersion,
		ConfigVersion:     st.Spec.ConfigVersion,
		Status:            st.Status,
		AnomalyRate:       anomalyRate(st),
		AnomalyLimit:      st.Spec.AnomalyRateLimit,
		Metrics:           results,
		AffectedScenarios: affectedScenarios(st),
	}

	switch {
	case !allSufficient:
		// Fixed-sample guard: never declare a winner early.
		receipt.Note = "fixed sample size not reached in one or more groups; continue collecting, no winner declared"
	case primaryCount == 0:
		receipt.StopReason = StopNoSignificance
		receipt.Status = StatusStopped
		e.stopLocked(st, StopNoSignificance, "no primary metric configured; cannot declare a winner", receipt.ID)
	case primaryFavorable && !guardrailRegressed:
		receipt.StopReason = StopWinDeclared
		receipt.DeclaredWinner = GroupTreatment
		receipt.Status = StatusStopped
		e.stopLocked(st, StopWinDeclared, "primary metric significantly favorable and no guardrail regressed", receipt.ID)
	default:
		receipt.StopReason = StopNoSignificance
		receipt.Status = StatusStopped
		detail := "fixed sample reached without significant favorable primary lift"
		if guardrailRegressed {
			detail = "fixed sample reached but a guardrail metric significantly regressed"
		}
		e.stopLocked(st, StopNoSignificance, detail, receipt.ID)
	}
	receipt.Status = st.Status
	st.Receipts = append(st.Receipts, *receipt)
	if err := e.repo.Save(st); err != nil {
		return nil, err
	}
	return receipt, nil
}

func currentObservations(st *ExperimentState) []Observation {
	out := make([]Observation, 0, len(st.Observations))
	for _, o := range st.Observations {
		if o.Epoch == st.Epoch {
			out = append(out, o)
		}
	}
	return out
}

func metricValues(spec MetricSpec, obs []Observation) (control, treatment []float64) {
	for _, o := range obs {
		v := extractValue(spec.Type, o)
		switch o.Group {
		case GroupControl:
			control = append(control, v)
		case GroupTreatment:
			treatment = append(treatment, v)
		}
	}
	return control, treatment
}

func extractValue(t MetricType, o Observation) float64 {
	switch t {
	case MetricErrorRate:
		return boolFloat(o.IsError)
	case MetricSuccessRate:
		return boolFloat(o.IsSuccess)
	default:
		return o.LatencyMS
	}
}

func boolFloat(b bool) float64 {
	if b {
		return 1
	}
	return 0
}

// isFavorable decides whether the treatment delta points in the metric's
// optimization direction, requiring the whole CI to stay on that side.
func isFavorable(t MetricType, ci stats.CI) bool {
	if t.HigherIsBetter() {
		return ci.Lower > 0
	}
	return ci.Upper < 0
}

func verdictText(sufficient, significant, favorable bool) string {
	if !sufficient {
		return "insufficient_sample"
	}
	if significant && favorable {
		return "significant_favorable"
	}
	if significant && !favorable {
		return "significant_unfavorable"
	}
	return "inconclusive"
}

func affectedScenarios(st *ExperimentState) []ScenarioImpact {
	type agg struct{ cN, tN, cErr, tErr, anomaly int }
	by := map[string]*agg{}
	for _, o := range currentObservations(st) {
		a := by[o.Scenario]
		if a == nil {
			a = &agg{}
			by[o.Scenario] = a
		}
		if o.Anomaly {
			a.anomaly++
		}
		if o.Group == GroupControl {
			a.cN++
			if o.IsError {
				a.cErr++
			}
		} else {
			a.tN++
			if o.IsError {
				a.tErr++
			}
		}
	}
	out := make([]ScenarioImpact, 0, len(by))
	for name, a := range by {
		total := a.cN + a.tN
		impact := ScenarioImpact{
			Scenario:       name,
			ControlN:       a.cN,
			TreatmentN:     a.tN,
			AnomalyRate:    float64(a.anomaly) / float64(max1(total)),
			ControlError:   float64(a.cErr) / float64(max1(a.cN)),
			TreatmentError: float64(a.tErr) / float64(max1(a.tN)),
		}
		if impact.AnomalyRate > 0 || impact.TreatmentError > impact.ControlError {
			impact.Note = fmt.Sprintf("scenario %s shows anomaly/error movement", name)
			out = append(out, impact)
		}
	}
	return out
}

func max1(n int) int {
	if n == 0 {
		return 1
	}
	return n
}
