// Package snapshot writes per-batch JSON file snapshots covering exception
// explanations and the historical disposition of every record.
package snapshot

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"

	"riskguard/internal/store"
)

// ExceptionEntry is one exception explanation extracted from the batch.
type ExceptionEntry struct {
	RecordID  string `json:"recordId"`
	GroupID   string `json:"groupId"`
	Policy    string `json:"policy"`
	RiskType  string `json:"riskType"`
	Decision  string `json:"decision"`
	Exception string `json:"exception"`
	Rule      string `json:"rule"`
}

// DispositionEntry is the retained history for one record.
type DispositionEntry struct {
	RecordID   string `json:"recordId"`
	GroupID    string `json:"groupId"`
	Variant    int    `json:"variant"`
	Policy     string `json:"policy"`
	Decision   string `json:"decision"`
	Status     string `json:"status"`
	Permission string `json:"permission"`
	RiskType   string `json:"riskType"`
	Reason     string `json:"reason"`
}

// File is the JSON shape persisted per batch.
type File struct {
	BatchID      string             `json:"batchId"`
	Policy       string             `json:"policy"`
	CreatedAt    string             `json:"createdAt"`
	SnapshotAt   string             `json:"snapshotAt"`
	TotalRecords int                `json:"totalRecords"`
	Exceptions   []ExceptionEntry   `json:"exceptions"`
	History      []DispositionEntry `json:"history"`
}

// Build renders the snapshot structure for a batch.
func Build(batch store.Batch, now time.Time) File {
	out := File{
		BatchID:      batch.ID,
		Policy:       string(batch.Policy),
		CreatedAt:    batch.CreatedAt,
		SnapshotAt:   now.UTC().Format(time.RFC3339),
		TotalRecords: len(batch.Records),
		Exceptions:   []ExceptionEntry{},
		History:      make([]DispositionEntry, 0, len(batch.Records)),
	}
	for _, record := range batch.Records {
		out.History = append(out.History, DispositionEntry{
			RecordID:   record.Request.ID,
			GroupID:    record.Request.GroupID,
			Variant:    record.Request.Variant,
			Policy:     string(record.Policy),
			Decision:   string(record.Decision),
			Status:     record.Status,
			Permission: string(record.Permission),
			RiskType:   string(record.RiskType),
			Reason:     record.Explained.Reason,
		})
		if record.Explained.Exception != "" {
			out.Exceptions = append(out.Exceptions, ExceptionEntry{
				RecordID:  record.Request.ID,
				GroupID:   record.Request.GroupID,
				Policy:    string(record.Policy),
				RiskType:  string(record.RiskType),
				Decision:  string(record.Decision),
				Exception: record.Explained.Exception,
				Rule:      record.Explained.PolicyRule,
			})
		}
	}
	sort.SliceStable(out.History, func(i, j int) bool {
		return out.History[i].RecordID < out.History[j].RecordID
	})
	sort.SliceStable(out.Exceptions, func(i, j int) bool {
		return out.Exceptions[i].RecordID < out.Exceptions[j].RecordID
	})
	return out
}

// Write persists the snapshot as indented JSON under dir and returns the
// file path. File names embed the batch id so repeated batches never
// overwrite each other.
func Write(dir string, file File) (string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("create snapshot dir: %w", err)
	}
	payload, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		return "", fmt.Errorf("marshal snapshot: %w", err)
	}
	name := fmt.Sprintf("snapshot-%s.json", file.BatchID)
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, payload, 0o644); err != nil {
		return "", fmt.Errorf("write snapshot: %w", err)
	}
	return path, nil
}
