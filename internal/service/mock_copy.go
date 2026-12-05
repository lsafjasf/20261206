package service

import (
	"fmt"

	"datasentinel/internal/auth"
	"datasentinel/internal/domain"
	"datasentinel/internal/export"
	"datasentinel/internal/mock"
)

// MockCopyRequest asks the local mock to produce a rewrite or translation.
type MockCopyRequest struct {
	ParentID    string              `json:"parent_id"`
	NewID       string              `json:"new_id"`
	Kind        domain.RelationType `json:"kind"`
	Language    string              `json:"language,omitempty"`
	BenchmarkID string              `json:"benchmark_id,omitempty"`
}

// GenerateMockCopy runs the mock job and ingests the output as a derived
// sample whose provenance points at the parent, then rebuilds clusters so
// the new copy joins the same near-duplicate cluster.
func (s *Service) GenerateMockCopy(req MockCopyRequest) (*mock.Job, *domain.Sample, []domain.Cluster, error) {
	parent, err := s.Store.GetSample(req.ParentID)
	if err != nil {
		return nil, nil, nil, err
	}
	if req.Kind != domain.RelationRewrite && req.Kind != domain.RelationTranslate {
		return nil, nil, nil, fmt.Errorf("kind must be rewrite or translation")
	}
	language := req.Language
	if language == "" {
		if req.Kind == domain.RelationTranslate {
			language = "fr"
		} else {
			language = parent.Provenance.Language
		}
	}

	job := s.Mock.Run(req.Kind, req.ParentID, parent.Content, language)
	if job.Status != mock.StatusCompleted {
		return &job, nil, nil, fmt.Errorf("mock job failed: %s", job.Error)
	}

	sample, clusters, err := s.Ingest(IngestRequest{
		ID:            req.NewID,
		Content:       job.Generated,
		Origin:        parent.Provenance.Origin,
		SourceRef:     "mock://" + job.ID,
		Language:      language,
		DerivedFromID: req.ParentID,
		Relation:      req.Kind,
		BenchmarkID:   req.BenchmarkID,
	})
	if err != nil {
		return &job, nil, nil, err
	}
	return &job, sample, clusters, nil
}

// Export writes a permission-filtered JSON file for the given role and
// returns the on-disk path plus the rendered payload.
func (s *Service) Export(role auth.Role) (string, export.Payload, error) {
	path, payload, err := s.Exporter.Write(role, s.Store.SnapshotAll())
	if err != nil {
		return "", export.Payload{}, err
	}
	return path, payload, nil
}
