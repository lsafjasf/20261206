package store

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"time"

	"actionaudit/internal/model"
)

type MockDataset struct {
	Plans []model.Plan `json:"plans"`
	Runs  []model.Run  `json:"runs"`
	Rules []model.Rule `json:"rules,omitempty"`
}

type MockIssue struct {
	Code    string `json:"code"`
	RunNo   int    `json:"runNo,omitempty"`
	Message string `json:"message"`
}

type RunNumberCheck struct {
	RunNo   int    `json:"runNo"`
	OK      bool   `json:"ok"`
	Message string `json:"message"`
}

type FailureCheck struct {
	RunNo        int             `json:"runNo"`
	Status       model.RunStatus `json:"status"`
	FailureCount int             `json:"failureCount"`
	OK           bool            `json:"ok"`
	Message      string          `json:"message"`
}

type PlanHashCheck struct {
	RunNo        int    `json:"runNo"`
	PlanID       string `json:"planId"`
	ClaimedHash  string `json:"claimedHash"`
	ComputedHash string `json:"computedHash"`
	Matched      bool   `json:"matched"`
}

type MockReport struct {
	OK                  bool             `json:"ok"`
	GeneratedAt         time.Time        `json:"generatedAt"`
	PlanCount           int              `json:"planCount"`
	RunCount            int              `json:"runCount"`
	RunNumbers          []int            `json:"runNumbers"`
	RunNumberUnique     bool             `json:"runNumberUnique"`
	DuplicateRunNumbers []int            `json:"duplicateRunNumbers,omitempty"`
	RunNumberChecks     []RunNumberCheck `json:"runNumberChecks"`
	FailureRecordsOK    bool             `json:"failureRecordsOk"`
	FailureChecks       []FailureCheck   `json:"failureChecks"`
	PlanHashCheckCount  int              `json:"planHashCheckCount"`
	PlanHashMatchCount  int              `json:"planHashMatchCount"`
	PlanHashChecks      []PlanHashCheck  `json:"planHashChecks"`
	Issues              []MockIssue      `json:"issues"`
}

func LoadMock(path string) (MockDataset, error) {
	var dataset MockDataset
	payload, err := os.ReadFile(path)
	if err != nil {
		return dataset, err
	}
	if err := json.Unmarshal(payload, &dataset); err != nil {
		return dataset, fmt.Errorf("parse mock %s: %w", path, err)
	}
	normalizePlans(dataset.Plans)
	return dataset, nil
}

func VerifyMock(dataset MockDataset) MockReport {
	report := MockReport{
		GeneratedAt:      time.Now().UTC(),
		PlanCount:        len(dataset.Plans),
		RunCount:         len(dataset.Runs),
		RunNumberUnique:  true,
		FailureRecordsOK: true,
		RunNumbers:       []int{},
		RunNumberChecks:  []RunNumberCheck{},
		FailureChecks:    []FailureCheck{},
		PlanHashChecks:   []PlanHashCheck{},
		Issues:           []MockIssue{},
	}
	planByID := map[string]model.Plan{}
	for _, plan := range dataset.Plans {
		planByID[plan.ID] = plan
	}
	seenRunNo := map[int]bool{}
	for _, run := range dataset.Runs {
		report.RunNumbers = append(report.RunNumbers, run.RunNo)
		check := RunNumberCheck{RunNo: run.RunNo, OK: true}
		if run.RunNo <= 0 {
			check.OK = false
			check.Message = "运行编号必须为正整数"
			report.RunNumberUnique = false
			report.Issues = append(report.Issues, MockIssue{Code: "run_no_invalid", RunNo: run.RunNo, Message: check.Message})
		} else if seenRunNo[run.RunNo] {
			check.OK = false
			check.Message = "运行编号重复"
			report.RunNumberUnique = false
			report.DuplicateRunNumbers = append(report.DuplicateRunNumbers, run.RunNo)
			report.Issues = append(report.Issues, MockIssue{Code: "run_no_duplicate", RunNo: run.RunNo, Message: check.Message})
		} else {
			seenRunNo[run.RunNo] = true
			check.Message = "运行编号唯一"
		}
		if !validRunStatus(run.Status) {
			check.OK = false
			check.Message = "未知运行状态 " + string(run.Status)
			report.Issues = append(report.Issues, MockIssue{Code: "run_status_invalid", RunNo: run.RunNo, Message: check.Message})
		}
		report.RunNumberChecks = append(report.RunNumberChecks, check)

		failureCheck := verifyFailures(run)
		if !failureCheck.OK {
			report.FailureRecordsOK = false
			report.Issues = append(report.Issues, MockIssue{Code: "failure_record_invalid", RunNo: run.RunNo, Message: failureCheck.Message})
		}
		report.FailureChecks = append(report.FailureChecks, failureCheck)

		if _, ok := planByID[run.PlanID]; !ok {
			report.Issues = append(report.Issues, MockIssue{Code: "plan_missing", RunNo: run.RunNo, Message: "运行引用的计划不存在: " + run.PlanID})
		}
	}
	sort.Ints(report.RunNumbers)
	sort.Ints(report.DuplicateRunNumbers)

	for _, run := range dataset.Runs {
		plan, ok := planByID[run.PlanID]
		if !ok {
			continue
		}
		check := PlanHashCheck{
			RunNo:        run.RunNo,
			PlanID:       plan.ID,
			ClaimedHash:  run.PlanHash,
			ComputedHash: plan.ComputeHash(),
			Matched:      run.PlanHash == plan.ComputeHash(),
		}
		if check.Matched {
			report.PlanHashMatchCount++
		}
		report.PlanHashCheckCount++
		report.PlanHashChecks = append(report.PlanHashChecks, check)
	}

	report.OK = len(report.Issues) == 0
	return report
}

func verifyFailures(run model.Run) FailureCheck {
	check := FailureCheck{
		RunNo:        run.RunNo,
		Status:       run.Status,
		FailureCount: len(run.Failures),
		OK:           true,
	}
	if run.Status == model.RunFailed && len(run.Failures) == 0 {
		check.OK = false
		check.Message = "失败运行缺少失败记录"
		return check
	}
	for _, failure := range run.Failures {
		if failure.Code == "" || failure.Message == "" {
			check.OK = false
			check.Message = "失败记录缺少 code 或 message"
			return check
		}
		if failure.RunNo != run.RunNo {
			check.OK = false
			check.Message = fmt.Sprintf("失败记录运行编号 %d 与运行 %d 不一致", failure.RunNo, run.RunNo)
			return check
		}
		if failure.StepID != "" {
			if _, ok := run.StepByID(failure.StepID); !ok {
				check.OK = false
				check.Message = fmt.Sprintf("失败记录引用未知步骤 %q", failure.StepID)
				return check
			}
		}
	}
	if len(run.Failures) == 0 {
		check.Message = "非失败运行无失败记录"
	} else {
		check.Message = "失败记录完整"
	}
	return check
}

func validRunStatus(status model.RunStatus) bool {
	switch status {
	case model.RunSuccess, model.RunFailed, model.RunRunning, model.RunCancelled, model.RunBlocked:
		return true
	default:
		return false
	}
}

func normalizePlans(plans []model.Plan) {
	for i := range plans {
		model.NormalizePlan(&plans[i])
	}
}

func DefaultRules() []model.Rule {
	seedTime := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	return []model.Rule{
		{
			ID:           "R-SEARCH-PARAMS",
			Version:      1,
			Description:  "联网搜索参数必须严格匹配计划",
			Tools:        []string{"search.web"},
			Capabilities: []string{"net.fetch"},
			ParamPolicy:  model.ParamStrict,
			ToolPolicy:   model.ToolStrict,
			UpdatedAt:    seedTime,
			UpdatedBy:    "seed",
		},
		{
			ID:           "R-CODE-EDIT",
			Version:      1,
			Description:  "代码编辑工具必须与计划和参数一致",
			Tools:        []string{"code.edit", "shell.write"},
			Capabilities: []string{"filesystem.write"},
			ParamPolicy:  model.ParamStrict,
			ToolPolicy:   model.ToolStrict,
			UpdatedAt:    seedTime,
			UpdatedBy:    "seed",
		},
		{
			ID:           "R-TEST-RUN",
			Version:      1,
			Description:  "测试执行参数必须严格匹配计划",
			Tools:        []string{"test.run"},
			Capabilities: []string{"process.exec"},
			ParamPolicy:  model.ParamStrict,
			ToolPolicy:   model.ToolStrict,
			UpdatedAt:    seedTime,
			UpdatedBy:    "seed",
		},
	}
}
