// Command demo exercises the service end to end and copies the validated
// archive into an artifacts directory for review.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"rewriteguard/internal/domain"
	"rewriteguard/internal/service"
)

func main() {
	dataDir := flag.String("data", "", "data directory (empty uses a temporary directory)")
	outDir := flag.String("out", "./artifacts", "artifact output directory")
	flag.Parse()

	dir := *dataDir
	cleanup := func() {}
	if dir == "" {
		tmp, err := os.MkdirTemp("", "rewriteguard-demo-*")
		if err != nil {
			fail(err)
		}
		dir = tmp
		cleanup = func() { _ = os.RemoveAll(tmp) }
	}
	defer cleanup()

	svc, err := service.New(service.Options{DataDir: dir})
	if err != nil {
		fail(err)
	}
	report, err := runDemo(svc)
	if err != nil {
		fail(err)
	}
	if err := os.MkdirAll(*outDir, 0o755); err != nil {
		fail(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "rewrite-archive.json"))
	if err != nil {
		fail(err)
	}
	if err := writeFile(filepath.Join(*outDir, "rewrite-archive.json"), raw); err != nil {
		fail(err)
	}
	reportBytes, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		fail(err)
	}
	reportBytes = append(reportBytes, '\n')
	if err := writeFile(filepath.Join(*outDir, "demo-report.json"), reportBytes); err != nil {
		fail(err)
	}
	fmt.Printf("rewrite archive: %s\n", filepath.Join(*outDir, "rewrite-archive.json"))
	fmt.Printf("demo report:     %s\n", filepath.Join(*outDir, "demo-report.json"))
	for _, item := range report.Items {
		fmt.Printf("- %s: %s (%s), sources=%d, invalidations=%d\n",
			item.MockID, item.SnapshotID, item.Status, item.RecallSources, item.Invalidations)
	}
}

type demoReport struct {
	GeneratedAt  time.Time                  `json:"generated_at"`
	Archive      string                     `json:"archive"`
	Verification domain.ArchiveVerification `json:"verification"`
	Items        []demoItem                 `json:"items"`
}

type demoItem struct {
	MockID        string   `json:"mock_id"`
	SnapshotID    string   `json:"snapshot_id"`
	Status        string   `json:"status"`
	RewriteIDs    []string `json:"rewrite_ids"`
	Invalidations int      `json:"invalidations"`
	RecallSources int      `json:"recall_sources"`
	Selected      string   `json:"selected,omitempty"`
	StopReason    string   `json:"stop_reason,omitempty"`
}

func runDemo(svc *service.Service) (demoReport, error) {
	report := demoReport{GeneratedAt: time.Now().UTC(), Archive: "rewrite-archive.json"}

	scope, err := svc.CreateSnapshot("amb-scope-phone")
	if err != nil {
		return report, err
	}
	if scope.Status != domain.SnapshotReady {
		return report, fmt.Errorf("scope snapshot status = %s", scope.Status)
	}
	group, err := svc.Query(scope.Snapshot.ID, service.QueryRequest{})
	if err != nil {
		return report, err
	}
	selection, _, err := svc.Select(scope.Snapshot.ID, service.SelectionRequest{
		RewriteID: "rw-02-scope_widen",
		Operator:  "demo-reviewer",
		Rationale: "scope widened to digital while every original filter stayed explicit",
	})
	if err != nil {
		return report, err
	}
	afterQuery, err := svc.Snapshot(scope.Snapshot.ID)
	if err != nil {
		return report, err
	}
	report.Items = append(report.Items, demoItem{
		MockID: "amb-scope-phone", SnapshotID: scope.Snapshot.ID, Status: afterQuery.Status,
		RewriteIDs: rewriteIDs(scope.Rewrites), RecallSources: group.SourceCount,
		Selected: selection.ChosenVariantID,
	})

	for _, mockID := range []string{"amb-neg-nuts", "amb-neg-laptop"} {
		record, err := svc.CreateSnapshot(mockID)
		if err != nil {
			return report, err
		}
		item := demoItem{
			MockID: mockID, SnapshotID: record.Snapshot.ID, Status: record.Status,
			RewriteIDs:    rewriteIDs(record.Rewrites),
			Invalidations: len(domain.Invalidations(record.Rewrites)),
		}
		_, err = svc.Query(record.Snapshot.ID, service.QueryRequest{})
		var stopped *service.StoppedError
		if !errors.As(err, &stopped) {
			return report, fmt.Errorf("%s should stop before recall, got %v", mockID, err)
		}
		if len(stopped.Invalidations) > 0 {
			item.StopReason = stopped.Invalidations[0].Reason
		}
		report.Items = append(report.Items, item)
	}
	verification, err := svc.VerifyArchive()
	if err != nil {
		return report, err
	}
	if !verification.Valid {
		return report, fmt.Errorf("archive verification failed: %v", verification.Errors)
	}
	report.Verification = verification
	return report, nil
}

func rewriteIDs(variants []domain.RewriteVariant) []string {
	out := make([]string, 0, len(variants))
	for _, rw := range variants {
		out = append(out, fmt.Sprintf("%s@v%d", rw.ID, rw.Version))
	}
	return out
}

func writeFile(path string, raw []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		os.Remove(name)
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		os.Remove(name)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(name)
		return err
	}
	return os.Rename(name, path)
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "demo:", err)
	os.Exit(1)
}
