package audit

import "actionaudit/internal/model"

func assess(run model.Run, audit model.Audit) (int, model.Verdict) {
	score := 100
	for _, receipt := range audit.Receipts {
		if receipt.Overreach {
			score -= 25
			continue
		}
		deviationCount := 0
		warningCount := 0
		for _, violation := range receipt.Violations {
			switch violation.Severity {
			case model.SeverityDeviation:
				deviationCount++
			case model.SeverityWarning:
				warningCount++
			}
		}
		if deviationCount > 0 {
			score -= 8
		} else if receipt.Observed == nil {
			score -= 4
		} else if warningCount > 0 {
			score -= 2
		}
	}
	if !audit.PlanHashMatch {
		score -= 10
	}
	if !audit.FailureRecordOK {
		score -= 5
	}
	if score < 0 {
		score = 0
	}

	verdict := model.VerdictClean
	switch {
	case len(audit.Overreach) > 0:
		verdict = model.VerdictOverreach
	case len(audit.Deviations) > 0:
		verdict = model.VerdictDeviation
	case len(audit.MissingSteps) > 0 || run.Status == model.RunFailed:
		verdict = model.VerdictIncomplete
	}
	return score, verdict
}
