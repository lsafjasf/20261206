package validator

import "regressionselector/internal/domain"

// ComputeConfidence 依据校验门和覆盖率计算 0-100 的置信度。
// 门控失败直接给 0，避免在安全项缺失等情况下给出虚高置信度。
func ComputeConfidence(report *domain.RunReport, recentHistorySampleCount int) domain.Confidence {
	confidence := domain.Confidence{}

	securitySelected, securityTotal := countSecurity(report)
	if securityTotal > 0 {
		confidence.SecurityCoverage = round2(float64(securitySelected) / float64(securityTotal))
	}

	ran := 0
	passed := 0
	for _, record := range report.Records {
		if record.Ran {
			ran++
		}
		if record.Status == domain.StatusPassed {
			passed++
		}
	}
	total := len(report.Records)
	if total > 0 {
		confidence.RunCoverage = round2(float64(ran) / float64(total))
	}
	if ran > 0 {
		confidence.PassRate = round2(float64(passed) / float64(ran))
	}

	historyCovered := 0
	for _, record := range report.Records {
		for _, reason := range record.Selection.Reasons {
			if reason == domain.ReasonHistoryFailure && record.Ran {
				historyCovered++
			}
		}
	}
	if recentHistorySampleCount > 0 {
		confidence.HistoryCoverage = round2(float64(historyCovered) / float64(recentHistorySampleCount))
	}

	confidence.GatePassed = report.Validation.Passed
	confidence.Gates = gateNames(report.Validation)
	if !confidence.GatePassed {
		confidence.Score = 0
		confidence.Level = "invalid"
		return confidence
	}

	score := 0.40*confidence.SecurityCoverage +
		0.25*confidence.RunCoverage +
		0.20*confidence.PassRate +
		0.15*confidence.HistoryCoverage
	confidence.Score = int(score*100 + 0.5)
	switch {
	case confidence.Score >= 85:
		confidence.Level = "high"
	case confidence.Score >= 65:
		confidence.Level = "medium"
	default:
		confidence.Level = "low"
	}
	return confidence
}

func gateNames(validation domain.ValidationReport) []string {
	names := make([]string, 0, len(validation.Checks))
	for _, check := range validation.Checks {
		if check.Passed {
			names = append(names, check.Name)
		}
	}
	return names
}

func round2(value float64) float64 {
	return float64(int(value*100+0.5)) / 100
}
