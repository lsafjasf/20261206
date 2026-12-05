// Command simulate runs the full deterministic migration lifecycle against a
// fixed virtual clock, writes every reviewable JSON artifact under data/,
// then runs the independent verifier and writes check-report.json.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"vectormigrate/internal/migrate"
	"vectormigrate/internal/store"
	"vectormigrate/internal/verify"
)

func main() {
	mockPath := flag.String("mock", "mock/vectors.json", "local vector mock path")
	dataDir := flag.String("data", "data", "JSON artifact directory")
	seed := flag.Int64("seed", 40052, "deterministic seed")
	batchSize := flag.Int("batch-size", 2, "shards per batch")
	windowSeconds := flag.Int("rollback-window", 1800, "rollback window seconds")
	repetitions := flag.Int("reps", 20, "latency samples per query")
	base := flag.String("base", "2026-12-06T00:00:00Z", "fixed virtual clock base (RFC3339)")
	failShards := flag.String("fail-shards", "shard-2", "comma-separated shards to fail on first run")
	flag.Parse()

	baseTime, err := time.Parse(time.RFC3339, *base)
	if err != nil {
		fmt.Fprintf(os.Stderr, "invalid -base: %v\n", err)
		os.Exit(2)
	}
	fails := splitCSV(*failShards)

	orch, err := migrate.New(migrate.Config{
		MockPath:      *mockPath,
		DataDir:       *dataDir,
		Seed:          *seed,
		BatchSize:     *batchSize,
		WindowSeconds: *windowSeconds,
		Clock:         migrate.NewVirtualClock(baseTime),
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "init: %v\n", err)
		os.Exit(2)
	}

	report, err := orch.RunLifecycle(migrate.LifecycleConfig{
		Seed:          *seed,
		BatchSize:     *batchSize,
		FailShards:    fails,
		WindowSeconds: *windowSeconds,
		Repetitions:   *repetitions,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "lifecycle: %v\n", err)
		os.Exit(2)
	}

	checkReport := verify.Verify(*dataDir, *mockPath)
	if err := store.WriteJSON(filepath.Join(*dataDir, migrate.ArtifactCheckReport), checkReport); err != nil {
		fmt.Fprintf(os.Stderr, "write check report: %v\n", err)
		os.Exit(2)
	}

	fmt.Printf("lifecycle %s run=%s ok=%v checks=%d\n", report.Scenario, report.RunID, report.OK, len(report.Checks))
	for _, ch := range report.Checks {
		mark := "PASS"
		if !ch.OK {
			mark = "FAIL"
		}
		fmt.Printf("  [%s] %s — %s\n", mark, ch.Name, ch.Detail)
	}
	fmt.Printf("verifier ok=%v checks=%d failures=%d\n", checkReport.OK, len(checkReport.Checks), len(checkReport.Failures))
	for _, f := range checkReport.Failures {
		fmt.Printf("  VERIFY FAIL: %s\n", f)
	}
	fmt.Printf("artifacts in %s:\n", *dataDir)
	for _, af := range report.Artifacts {
		fmt.Printf("  - %s (%d bytes, sha256 %s)\n", af.Name, af.Bytes, af.SHA256[:12])
	}
	if !report.OK || !checkReport.OK {
		os.Exit(1)
	}
}

func splitCSV(s string) []string {
	if s == "" {
		return nil
	}
	out := []string{}
	start := 0
	for i := 0; i <= len(s); i++ {
		if i == len(s) || s[i] == ',' {
			part := trimSpace(s[start:i])
			if part != "" {
				out = append(out, part)
			}
			start = i + 1
		}
	}
	return out
}

func trimSpace(s string) string {
	for len(s) > 0 && (s[0] == ' ' || s[0] == '\t') {
		s = s[1:]
	}
	for len(s) > 0 && (s[len(s)-1] == ' ' || s[len(s)-1] == '\t') {
		s = s[:len(s)-1]
	}
	return s
}
