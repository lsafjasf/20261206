package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"datacard/internal/datacard"
)

type demoReport struct {
	Scenario        string                     `json:"scenario"`
	SeedDir         string                     `json:"seed_dir"`
	ArchivePath     string                     `json:"archive_path"`
	ManualNote      string                     `json:"manual_note"`
	DiffV1ToV2      datacard.SchemaDiff        `json:"diff_v1_to_v2"`
	ActivationEvent datacard.ControlEvent      `json:"activation_event"`
	RollbackEvent   datacard.ControlEvent      `json:"rollback_event"`
	FinalV1Card     datacard.DataCard          `json:"final_v1_card"`
	V2Card          datacard.DataCard          `json:"v2_card"`
	Revisions       []datacard.SegmentRevision `json:"revisions"`
	Checks          map[string]bool            `json:"checks"`
}

func main() {
	seedDir := flag.String("seed-dir", "data", "seed directory")
	archivePath := flag.String("state", "var/datacard-demo-archive.json", "persisted JSON archive")
	outputPath := flag.String("output", "artifacts/data-card-demo.json", "demo report output")
	flag.Parse()

	logger := slog.New(slog.NewTextHandler(os.Stdout, nil))
	seed, err := datacard.LoadSeed(*seedDir)
	if err != nil {
		logger.Error("load seed", "error", err)
		os.Exit(1)
	}
	service, err := datacard.NewService(seed, *archivePath, nil)
	if err != nil {
		logger.Error("create service", "error", err)
		os.Exit(1)
	}

	manualNote := "人工说明：order_amount 的分/元口径必须按版本解释；自动重算只能更新统计，不能覆盖本说明。"
	noteCard, _, err := service.PatchSegment("orders", "v1", "order_amount",
		string(datacard.SegmentManualNote), datacard.SegmentPatchRequest{
			Actor:  "data-steward-lin",
			Value:  manualNote,
			Reason: "演示：回滚前后保护人工说明",
			Source: &datacard.SourceRef{
				Type: "manual_review", ID: "demo-manual-note-001",
				URI: "internal://governance/reviews/demo-001", Note: "数据治理人工说明",
			},
		})
	if err != nil {
		logger.Error("patch manual note", "error", err)
		os.Exit(1)
	}
	_ = noteCard

	diff, err := service.Diff("orders", "v1", "v2")
	if err != nil {
		logger.Error("compare schemas", "error", err)
		os.Exit(1)
	}
	activationCard, activationEvent, err := service.ActivateVersion("orders", "v2", datacard.ControlRequest{
		Actor:  "governance-chen",
		Reason: "演示：发布删除字段与单位变更的 v2",
	})
	if err != nil {
		logger.Error("activate v2", "error", err)
		os.Exit(1)
	}
	_ = activationCard

	finalV1, rollbackEvent, err := service.RollbackVersion("orders", "v1", datacard.ControlRequest{
		Actor:  "governance-chen",
		Reason: "演示：表结构回滚后重算旧数据卡",
	})
	if err != nil {
		logger.Error("rollback v1", "error", err)
		os.Exit(1)
	}
	v2Card, err := service.Card("orders", "v2")
	if err != nil {
		logger.Error("read v2 card", "error", err)
		os.Exit(1)
	}

	preserved := false
	restoredLegacy := false
	for _, field := range finalV1.Fields {
		if field.Name == "order_amount" && field.ManualNote != nil && field.ManualNote.Value == manualNote {
			preserved = true
		}
		if field.Name == "legacy_channel" {
			restoredLegacy = true
		}
	}
	report := demoReport{
		Scenario:        "manual revision -> schema v2 deletion/unit change -> rollback v1 recompute",
		SeedDir:         *seedDir,
		ArchivePath:     *archivePath,
		ManualNote:      manualNote,
		DiffV1ToV2:      diff,
		ActivationEvent: activationEvent,
		RollbackEvent:   rollbackEvent,
		FinalV1Card:     finalV1,
		V2Card:          v2Card,
		Revisions:       service.Revisions("orders", "v1", "order_amount"),
		Checks: map[string]bool{
			"v2_records_deleted_field":        len(diff.RemovedFields) == 1 && diff.RemovedFields[0] == "legacy_channel",
			"v2_records_unit_changes":         len(diff.UnitChanges) == 2,
			"rollback_restores_deleted_field": restoredLegacy,
			"rollback_recomputes_generation":  finalV1.Generation >= 3,
			"manual_note_preserved":           preserved,
			"archive_json_written":            fileExists(*archivePath),
		},
	}

	if err := writeReport(*outputPath, report); err != nil {
		logger.Error("write report", "error", err)
		os.Exit(1)
	}
	fmt.Printf("demo report written: %s\n", *outputPath)
	fmt.Printf("checks: %+v\n", report.Checks)
	if !allChecksPass(report.Checks) {
		os.Exit(2)
	}
}

func writeReport(path string, report demoReport) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	payload, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	payload = append(payload, '\n')
	return os.WriteFile(path, payload, 0o644)
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func allChecksPass(checks map[string]bool) bool {
	for _, ok := range checks {
		if !ok {
			return false
		}
	}
	return true
}
