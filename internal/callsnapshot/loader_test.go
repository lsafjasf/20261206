package callsnapshot

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadRejectsChecksumMismatch(t *testing.T) {
	dir := t.TempDir()
	snapshot := `{"schemaVersion":1,"snapshotId":"cs-1","callerId":"caller-1","callerVersion":"1.0.0","releaseBatch":"batch-1","capturedAt":"2026-11-20T00:00:00Z","calls":[]}`
	if err := os.WriteFile(filepath.Join(dir, "snapshot.json"), []byte(snapshot), 0o644); err != nil {
		t.Fatal(err)
	}
	manifest := `{"callers":[{"id":"caller-1","currentVersion":"1.0.0","versions":[{"version":"1.0.0","releaseBatch":"batch-1","snapshotId":"cs-1","snapshotFile":"snapshot.json","sha256":"` +
		strings.Repeat("0", 64) + `"}]}]}`
	if err := os.WriteFile(filepath.Join(dir, "callers.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(filepath.Join(dir, "callers.json"), dir); err == nil {
		t.Fatal("expected checksum mismatch to reject the snapshot")
	} else if !strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatalf("unexpected error: %v", err)
	}
}
