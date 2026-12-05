package demo

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"tooltrace/internal/app"
)

func observedPath(root string) string {
	return filepath.Join(app.ResolvePaths(root).Root, "observed.json")
}

// SaveObserved persists the scenario responses so a later check command can
// verify state without rerunning the tools.
func SaveObserved(root string, observed Observed) error {
	data, err := json.MarshalIndent(observed, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal observed: %w", err)
	}
	if err := os.WriteFile(observedPath(root), data, 0o644); err != nil {
		return fmt.Errorf("write observed: %w", err)
	}
	return nil
}

// LoadObserved reads the responses captured by an earlier demo run.
func LoadObserved(root string) (Observed, error) {
	data, err := os.ReadFile(observedPath(root))
	if err != nil {
		return Observed{}, fmt.Errorf("read observed state (run 'provtrace demo' first): %w", err)
	}
	var observed Observed
	if err := json.Unmarshal(data, &observed); err != nil {
		return Observed{}, fmt.Errorf("parse observed state: %w", err)
	}
	return observed, nil
}
