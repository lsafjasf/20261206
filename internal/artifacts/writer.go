package artifacts

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"regressionselector/internal/domain"
)

// FilePaths 是一次运行产出的 JSON 文件位置。
type FilePaths struct {
	Dir        string `json:"dir"`
	Selection  string `json:"selection"`
	Exclusions string `json:"exclusions"`
	Snapshots  string `json:"snapshots"`
	RunRecords string `json:"runRecords"`
	Confidence string `json:"confidence"`
}

// Write 在硬性校验通过后写出全部 JSON；未通过则拒绝落盘并返回错误。
func Write(dir string, report *domain.RunReport) (*FilePaths, error) {
	if !report.Validation.Passed {
		return nil, errors.New("校验未通过，拒绝写出快照/排除/置信度文件：" + joinErrors(report.Validation.Errors))
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	paths := &FilePaths{
		Dir:        dir,
		Selection:  filepath.Join(dir, "selection.json"),
		Exclusions: filepath.Join(dir, "exclusions.json"),
		Snapshots:  filepath.Join(dir, "snapshots.json"),
		RunRecords: filepath.Join(dir, "run_records.json"),
		Confidence: filepath.Join(dir, "confidence.json"),
	}

	if err := atomicWriteJSON(paths.Selection, report.Selection); err != nil {
		return nil, err
	}
	exclusionDoc := map[string]any{
		"changeId":                   report.ChangeID,
		"exclusions":                 report.Selection.Exclusions,
		"rejectedSecurityExclusions": report.Selection.RejectedSecurityExclusions,
	}
	if err := atomicWriteJSON(paths.Exclusions, exclusionDoc); err != nil {
		return nil, err
	}
	if err := atomicWriteJSON(paths.Snapshots, map[string]any{
		"changeId":  report.ChangeID,
		"snapshots": report.Snapshots,
	}); err != nil {
		return nil, err
	}
	if err := atomicWriteJSON(paths.RunRecords, map[string]any{
		"changeId": report.ChangeID,
		"records":  report.Records,
	}); err != nil {
		return nil, err
	}
	if err := atomicWriteJSON(paths.Confidence, map[string]any{
		"changeId":   report.ChangeID,
		"validation": report.Validation,
		"confidence": report.Confidence,
	}); err != nil {
		return nil, err
	}
	return paths, nil
}

func atomicWriteJSON(path string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func joinErrors(errs []string) string {
	combined := ""
	for index, err := range errs {
		if index > 0 {
			combined += "; "
		}
		combined += err
	}
	return combined
}
