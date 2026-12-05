package runner

import (
	"strings"

	"regressionselector/internal/domain"
	"regressionselector/internal/mock"
)

func (r *Runner) runOne(token string, sample domain.Sample, change domain.ChangeRequest, reason domain.SelectionReason) domain.RunRecord {
	started := r.now().UTC()
	record := domain.RunRecord{
		SampleID:  sample.ID,
		Category:  sample.Category,
		Security:  sample.Security,
		Selection: reason,
		StartedAt: started,
		Ran:       true,
	}

	before, beforeAuth := r.server.Call(token, sample, mock.Before, change)
	after, afterAuth := r.server.Call(token, sample, mock.After, change)

	auth := firstAuthError(beforeAuth, afterAuth)
	if auth != nil {
		record.Status = domain.StatusAuthDenied
		record.Ran = false
		record.Snapshot = &domain.Snapshot{
			SampleID: sample.ID,
			Permission: domain.PermissionEvidence{
				Authorized: false,
				HTTPStatus: auth.Status,
				Code:       auth.Code,
				Message:    auth.Message,
			},
		}
		record.FailureNote = "权限校验未通过，样本未执行：" + auth.Error()
		record.FinishedAt = r.now().UTC()
		return record
	}

	tokenInfo, _ := r.server.Authorize(token)
	allDiffs := mock.DiffPaths(before.Body, after.Body)
	unexpected := filterUnexpected(allDiffs, sample.AllowedDriftPaths)

	record.Snapshot = &domain.Snapshot{
		SampleID:        sample.ID,
		BeforeStatus:    before.Status,
		AfterStatus:     after.Status,
		BeforeBody:      before.Body,
		AfterBody:       after.Body,
		AllDiffPaths:    allDiffs,
		UnexpectedDiffs: unexpected,
		Permission: domain.PermissionEvidence{
			TokenRole:   tokenInfo.Role,
			TokenScopes: append([]string{}, tokenInfo.Scopes...),
			Authorized:  true,
			HTTPStatus:  200,
		},
	}

	switch {
	case before.Status != sample.ExpectStatus || after.Status != sample.ExpectStatus:
		record.Status = domain.StatusFailed
		record.FailureNote = "响应状态码与预期不一致"
	case len(unexpected) > 0:
		record.Status = domain.StatusFailed
		record.FailureNote = "稳定路径出现未授权差异：" + strings.Join(unexpected, ",")
	default:
		record.Status = domain.StatusPassed
	}
	record.FinishedAt = r.now().UTC()
	return record
}

// filterUnexpected 保留不在允许漂移白名单内的差异路径。
// 白名单支持精确匹配与 *. 通配（如 data.rules.*.id）。
func filterUnexpected(diffs, allowed []string) []string {
	var unexpected []string
	for _, diff := range diffs {
		if !isAllowed(diff, allowed) {
			unexpected = append(unexpected, diff)
		}
	}
	return unexpected
}

func isAllowed(diff string, allowed []string) bool {
	for _, pattern := range allowed {
		if pattern == diff {
			return true
		}
		if strings.Contains(pattern, "*.") && wildcardMatch(pattern, diff) {
			return true
		}
	}
	return false
}

// wildcardMatch 把 *. 视为任意单段，逐段比较。
func wildcardMatch(pattern, actual string) bool {
	p := strings.Split(pattern, ".")
	a := strings.Split(actual, ".")
	if len(p) != len(a) {
		return false
	}
	for index := range p {
		if p[index] != "*" && p[index] != a[index] {
			return false
		}
	}
	return true
}

func firstAuthError(errs ...*mock.AuthError) *mock.AuthError {
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}
