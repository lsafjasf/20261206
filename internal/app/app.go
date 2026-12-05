package app

import (
	"time"

	"regressionselector/internal/artifacts"
	"regressionselector/internal/catalog"
	"regressionselector/internal/domain"
	"regressionselector/internal/mock"
	"regressionselector/internal/runner"
	"regressionselector/internal/selector"
	"regressionselector/internal/validator"
)

// DefaultNow 是演示与测试共用的固定时钟，保证结果可复现。
var DefaultNow = time.Date(2026, 12, 6, 2, 0, 0, 0, time.UTC)

// App 聚合目录数据与运行依赖。
type App struct {
	Graph   *domain.Graph
	Samples []domain.Sample
	History []domain.HistoryFailure
	Tokens  []catalog.Token
	Now     time.Time
}

// Load 从内嵌目录初始化应用。
func Load() (*App, error) {
	graph, samples, history, tokens, err := catalog.Load()
	if err != nil {
		return nil, err
	}
	return &App{
		Graph:   graph,
		Samples: samples,
		History: history,
		Tokens:  tokens,
		Now:     DefaultNow,
	}, nil
}

// Select 仅执行子集选择。
func (a *App) Select(change domain.ChangeRequest) *domain.SelectionResult {
	if change.RequestedAt.IsZero() {
		change.RequestedAt = a.Now
	}
	sel := selector.New(a.Samples, a.Graph, a.History, a.Now)
	return sel.Select(change)
}

// RunResult 是一次完整运行的返回。
type RunResult struct {
	Report *domain.RunReport
	Paths  *artifacts.FilePaths
	Err    error
}

// Run 执行选择、mock 运行、校验、置信度，并在校验通过后落盘。
func (a *App) Run(token string, change domain.ChangeRequest, driftSampleIDs []string, outDir string) RunResult {
	selection := a.Select(change)
	server := mock.New(a.Tokens, driftSampleIDs)
	clock := a.Now
	r := runner.New(server, a.Samples, func() time.Time {
		clock = clock.Add(time.Millisecond)
		return clock
	})
	report := r.Execute(token, change, selection)
	report.Validation = validator.Validate(report)
	report.Confidence = validator.ComputeConfidence(report, a.recentHistoryCount())

	paths, err := artifacts.Write(outDir, report)
	return RunResult{Report: report, Paths: paths, Err: err}
}

func (a *App) recentHistoryCount() int {
	seen := map[string]bool{}
	for _, failure := range a.History {
		if a.Now.Sub(failure.At) <= selector.HistoryWindow {
			seen[failure.SampleID] = true
		}
	}
	return len(seen)
}

// Authorize 暴露 mock 权限校验，供 HTTP 健康/调试使用。
func (a *App) Authorize(token string, driftSampleIDs []string) (*catalog.Token, *mock.AuthError) {
	return mock.New(a.Tokens, driftSampleIDs).Authorize(token)
}
