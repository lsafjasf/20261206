package validator

import (
	"fmt"

	"regressionselector/internal/domain"
)

// Validate 在 JSON 落盘前执行硬性校验，任一不过即整体失败。
func Validate(report *domain.RunReport) domain.ValidationReport {
	validation := domain.ValidationReport{Passed: true}
	add := func(name string, passed bool, detail string) {
		validation.Checks = append(validation.Checks, domain.Check{Name: name, Passed: passed, Detail: detail})
		if !passed {
			validation.Passed = false
			validation.Errors = append(validation.Errors, name+": "+detail)
		}
	}

	securitySelected, securityTotal := countSecurity(report)
	add("security_categories_fully_run",
		securitySelected == securityTotal && securityTotal > 0,
		fmt.Sprintf("安全样本 %d/%d 全量入选", securitySelected, securityTotal))

	excludedPassed := 0
	authDenied := 0
	securityAuthDenied := 0
	failed := 0
	ranWithoutPermission := 0
	unexpected := 0
	for _, record := range report.Records {
		if record.Skipped && record.Status == domain.StatusPassed {
			excludedPassed++
		}
		switch record.Status {
		case domain.StatusAuthDenied:
			authDenied++
			if record.Security {
				securityAuthDenied++
			}
		case domain.StatusFailed:
			failed++
		}
		if record.Ran && (record.Snapshot == nil || !record.Snapshot.Permission.Authorized) {
			ranWithoutPermission++
		}
		if record.Snapshot != nil && len(record.Snapshot.UnexpectedDiffs) > 0 {
			unexpected += len(record.Snapshot.UnexpectedDiffs)
		}
	}

	add("skipped_samples_not_marked_passed",
		excludedPassed == 0,
		fmt.Sprintf("跳过样本被误记为通过的数量=%d", excludedPassed))
	add("no_run_without_permission",
		ranWithoutPermission == 0,
		fmt.Sprintf("无权限证据的运行数量=%d", ranWithoutPermission))
	add("no_auth_denial",
		authDenied == 0,
		fmt.Sprintf("权限拒绝的样本数量=%d（安全项不可跳过）", authDenied))
	add("security_never_skipped_or_denied",
		securityAuthDenied == 0,
		fmt.Sprintf("安全样本被权限拦截数量=%d", securityAuthDenied))
	add("no_unexpected_stable_drift",
		unexpected == 0,
		fmt.Sprintf("稳定路径未授权差异数量=%d", unexpected))

	ranCount := 0
	passedCount := 0
	for _, record := range report.Records {
		if record.Ran {
			ranCount++
		}
		if record.Status == domain.StatusPassed {
			passedCount++
		}
	}
	add("selection_evidence_complete",
		ranCount == report.Selection.SelectedCount && ranCount > 0,
		fmt.Sprintf("入选 %d 条、实际运行 %d 条", report.Selection.SelectedCount, ranCount))
	add("no_failed_sample",
		failed == 0,
		fmt.Sprintf("失败样本数量=%d", failed))

	return validation
}

func countSecurity(report *domain.RunReport) (selected, total int) {
	total = report.Selection.SecurityTotal
	for _, id := range report.Selection.SelectedIDs {
		for _, record := range report.Records {
			if record.SampleID == id && record.Security {
				selected++
				break
			}
		}
	}
	return selected, total
}
