package verify

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"vectormigrate/internal/migrate"
)

func mockPath(t *testing.T) string {
	t.Helper()
	for _, p := range []string{"../../mock/vectors.json", "mock/vectors.json"} {
		if _, err := os.Stat(p); err == nil {
			abs, _ := filepath.Abs(p)
			return abs
		}
	}
	t.Skip("mock fixture missing")
	return ""
}

func TestVerifyPassesForFreshLifecycleArtifacts(t *testing.T) {
	dir := t.TempDir()
	orch, err := migrate.New(migrate.Config{
		MockPath:      mockPath(t),
		DataDir:       dir,
		Seed:          40052,
		BatchSize:     2,
		WindowSeconds: 1800,
		Clock:         migrate.NewVirtualClock(time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)),
	})
	if err != nil {
		t.Fatal(err)
	}
	report, err := orch.RunLifecycle(migrate.LifecycleConfig{Seed: 40052, Repetitions: 6})
	if err != nil || !report.OK {
		t.Fatalf("lifecycle failed: err=%v reportOK=%v", err, report != nil && report.OK)
	}
	check := Verify(dir, mockPath(t))
	if !check.OK {
		for _, f := range check.Failures {
			t.Errorf("verifier failure: %s", f)
		}
		t.Fatal("Verify did not pass on canonical artifacts")
	}
	if len(check.Checks) < 10 {
		t.Fatalf("expected >=10 checks, got %d", len(check.Checks))
	}
}

func TestVerifyDetectsMissingArtifacts(t *testing.T) {
	check := Verify(t.TempDir(), "")
	if check.OK {
		t.Fatal("verifier must fail when artifacts are absent")
	}
}
