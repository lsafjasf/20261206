package replay

import (
	"encoding/json"
	"fmt"
	"os"

	"localesvc/internal/locale"
)

// Sample 是一条录制好的本地 mock 回放样本，聚焦时区与金额。
type Sample struct {
	Name            string      `json:"name"`
	Locale          string      `json:"locale"`
	Kind            locale.Kind `json:"kind"`
	Raw             string      `json:"raw"`
	ExpectLocalized string      `json:"expectLocalized"`
	ExpectZone      string      `json:"expectZone,omitempty"`
	ExpectCurrency  string      `json:"expectCurrency,omitempty"`
}

// Suite 是一次回放的完整样本集，携带调用方与运行编号用于核对。
type Suite struct {
	CallerID  string   `json:"callerId"`
	RunNumber string   `json:"runNumber"`
	Samples   []Sample `json:"samples"`
}

// SampleResult 记录单条样本的断言情况。
type SampleResult struct {
	Name   string `json:"name"`
	Pass   bool   `json:"pass"`
	Detail string `json:"detail"`
}

// Result 是整轮回放报告。
type Result struct {
	CallerID  string         `json:"callerId"`
	RunNumber string         `json:"runNumber"`
	Pass      bool           `json:"pass"`
	Results   []SampleResult `json:"results"`
}

// LoadSuite 从 JSON 文件读取回放样本集。
func LoadSuite(path string) (Suite, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Suite{}, err
	}
	var suite Suite
	if err := json.Unmarshal(data, &suite); err != nil {
		return Suite{}, fmt.Errorf("parse replay suite: %w", err)
	}
	return suite, nil
}

// Runner 基于格式化引擎做确定性回放，不依赖外部服务。
type Runner struct {
	engine *locale.Engine
}

func NewRunner(engine *locale.Engine) *Runner {
	return &Runner{engine: engine}
}

// Run 先核对调用方与运行编号，不匹配立即失败；随后回放全部样本。
func (r *Runner) Run(suite Suite, expectCaller, expectRun string) (Result, error) {
	if suite.CallerID != expectCaller {
		return Result{}, fmt.Errorf("caller mismatch: suite=%q expect=%q", suite.CallerID, expectCaller)
	}
	if suite.RunNumber != expectRun {
		return Result{}, fmt.Errorf("run number mismatch: suite=%q expect=%q", suite.RunNumber, expectRun)
	}

	result := Result{CallerID: suite.CallerID, RunNumber: suite.RunNumber, Pass: true}
	for _, sample := range suite.Samples {
		sr := SampleResult{Name: sample.Name, Pass: true}
		tag, err := locale.ParseTag(sample.Locale)
		if err != nil {
			sr.fail(err.Error())
			result.Results = append(result.Results, sr)
			result.Pass = false
			continue
		}
		rules, err := r.engine.RulesOf(tag)
		if err != nil {
			sr.fail(err.Error())
			result.Results = append(result.Results, sr)
			result.Pass = false
			continue
		}
		if sample.ExpectZone != "" && rules.Date.Zone != sample.ExpectZone {
			sr.fail(fmt.Sprintf("zone: got %q want %q", rules.Date.Zone, sample.ExpectZone))
		}
		if sample.ExpectCurrency != "" && rules.Currency.Code != sample.ExpectCurrency {
			sr.fail(fmt.Sprintf("currency: got %q want %q", rules.Currency.Code, sample.ExpectCurrency))
		}
		got, _, err := r.engine.Format(tag, sample.Kind, sample.Raw)
		if err != nil {
			sr.fail(err.Error())
		} else if got != sample.ExpectLocalized {
			sr.fail(fmt.Sprintf("localized: got %q want %q", got, sample.ExpectLocalized))
		}
		if !sr.Pass {
			result.Pass = false
		}
		result.Results = append(result.Results, sr)
	}
	return result, nil
}

func (sr *SampleResult) fail(detail string) {
	sr.Pass = false
	if sr.Detail == "" {
		sr.Detail = detail
	} else {
		sr.Detail += "; " + detail
	}
}
