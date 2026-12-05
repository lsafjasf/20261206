package attach

import (
	"fmt"
	"os"
	"path/filepath"
)

var exportedEvidenceFiles = map[string]string{
	"state.json":       "attachment-state.json",
	"uploads.json":     "upload-records.json",
	"callbacks.json":   "callback-records.json",
	"cleanups.json":    "cleanup-results.json",
	"tasks.json":       "task-records.json",
	"demo-report.json": "demo-report.json",
}

func ExportArtifacts(dataDir, artifactDir string) error {
	if err := os.MkdirAll(artifactDir, 0o755); err != nil {
		return fmt.Errorf("create artifact directory: %w", err)
	}
	for sourceName, targetName := range exportedEvidenceFiles {
		sourcePath := filepath.Join(dataDir, sourceName)
		data, err := os.ReadFile(sourcePath)
		if err != nil {
			return fmt.Errorf("read %s: %w", sourceName, err)
		}
		targetPath := filepath.Join(artifactDir, targetName)
		if err := os.WriteFile(targetPath, data, 0o644); err != nil {
			return fmt.Errorf("write %s: %w", targetName, err)
		}
	}
	return nil
}
