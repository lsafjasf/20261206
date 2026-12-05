// Package export renders pipeline state into permission-filtered JSON files.
package export

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"datasentinel/internal/auth"
	"datasentinel/internal/domain"
	"datasentinel/internal/model"
	"datasentinel/internal/store"
)

// Manifest describes what a role is allowed to receive.
type Manifest struct {
	Role              auth.Role         `json:"role"`
	Granted           []auth.Permission `json:"granted_permissions"`
	GeneratedAt       time.Time         `json:"generated_at"`
	IncludesLeakPaths bool              `json:"includes_leak_paths"`
	IncludesEvidence  bool              `json:"includes_evidence"`
	IncludesOldModels bool              `json:"includes_old_model_versions"`
}

// Payload is the on-disk JSON document delivered to a role.
type Payload struct {
	Manifest      Manifest              `json:"manifest"`
	Samples       []domain.Sample       `json:"samples"`
	Clusters      []map[string]any      `json:"clusters"`
	Benchmarks    []domain.Benchmark    `json:"benchmarks,omitempty"`
	Notifications []domain.Notification `json:"notifications,omitempty"`
	Audit         []store.AuditEntry    `json:"audit_log,omitempty"`
	ModelVersions []model.Version       `json:"model_versions,omitempty"`
	ActiveModel   *model.Version        `json:"active_model,omitempty"`
}

// Exporter writes role-scoped JSON files into an output directory.
type Exporter struct {
	dir      string
	registry *model.Registry
	clock    func() time.Time
}

func New(dir string, registry *model.Registry, clock func() time.Time) *Exporter {
	if clock == nil {
		clock = time.Now
	}
	return &Exporter{dir: dir, registry: registry, clock: clock}
}

// Write builds a filtered payload and persists it as
// <dir>/export-<role>-<unix>.json, returning the file path.
func (e *Exporter) Write(role auth.Role, snap store.Snapshot) (string, Payload, error) {
	manifest := Manifest{
		Role:              role,
		Granted:           auth.Permissions(role),
		GeneratedAt:       e.clock(),
		IncludesLeakPaths: auth.Can(role, auth.PermLeakRead),
		IncludesEvidence:  auth.Can(role, auth.PermEvidenceRead),
		IncludesOldModels: auth.Can(role, auth.PermModelRead),
	}

	payload := Payload{Manifest: manifest, Samples: filterSamples(role, snap.Samples)}
	payload.Clusters = filterClusters(role, snap.Clusters)

	if auth.Can(role, auth.PermBenchmarkRead) {
		payload.Benchmarks = snap.Benchmarks
		payload.Notifications = snap.Notifications
	}
	if auth.Can(role, auth.PermExportSensitive) {
		payload.Audit = snap.Audit
	}
	if auth.Can(role, auth.PermModelRead) {
		payload.ModelVersions = e.registry.List()
		active := e.registry.Active()
		payload.ActiveModel = &active
	}

	if err := os.MkdirAll(e.dir, 0o755); err != nil {
		return "", Payload{}, err
	}
	name := fmt.Sprintf("export-%s-%d.json", role, e.clock().UnixNano())
	path := filepath.Join(e.dir, name)
	data, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return "", Payload{}, err
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return "", Payload{}, err
	}
	return path, payload, nil
}

// filterSamples always includes isolation/withdrawal records but strips full
// content for viewers, who only receive status-level visibility.
func filterSamples(role auth.Role, in []domain.Sample) []domain.Sample {
	out := make([]domain.Sample, 0, len(in))
	for _, s := range in {
		if role == auth.RoleViewer {
			s.Content = redact(s.Content)
			s.History = nil
		}
		out = append(out, s)
	}
	return out
}

// filterClusters removes evidence trees and leak paths from roles without
// the matching permission.
func filterClusters(role auth.Role, in []domain.Cluster) []map[string]any {
	out := make([]map[string]any, 0, len(in))
	for _, c := range in {
		entry := map[string]any{
			"id":           c.ID,
			"sample_ids":   c.SampleIDs,
			"contaminated": c.Contaminated,
			"version":      c.Version,
			"updated_at":   c.UpdatedAt,
		}
		if auth.Can(role, auth.PermEvidenceRead) {
			entry["evidence_tree"] = c.Tree
		}
		if auth.Can(role, auth.PermLeakRead) && c.LeakPath != nil {
			entry["leak_path"] = c.LeakPath
		}
		out = append(out, entry)
	}
	return out
}

func redact(s string) string {
	if s == "" {
		return s
	}
	return "[redacted:" + fmt.Sprintf("%d", len([]rune(s))) + "-runes]"
}
