// Package service orchestrates the store, clustering engine, mocks and
// exporter behind a single application-facing API.
package service

import (
	"fmt"
	"time"

	"datasentinel/internal/cluster"
	"datasentinel/internal/domain"
	"datasentinel/internal/export"
	"datasentinel/internal/fingerprint"
	"datasentinel/internal/mock"
	"datasentinel/internal/model"
	"datasentinel/internal/store"
)

// Service is the application facade.
type Service struct {
	Store    *store.Store
	Registry *model.Registry
	Mock     *mock.Generator
	Exporter *export.Exporter
	clock    func() time.Time
}

func New(dataDir string, clock func() time.Time) *Service {
	if clock == nil {
		clock = time.Now
	}
	st := store.New(clock)
	registry := model.NewRegistry(clock)
	return &Service{
		Store:    st,
		Registry: registry,
		Mock:     mock.NewGenerator(clock),
		Exporter: export.New(dataDir+"/exports", registry, clock),
		clock:    clock,
	}
}

// IngestRequest is the inbound payload for creating one sample.
type IngestRequest struct {
	ID            string              `json:"id"`
	Content       string              `json:"content"`
	Origin        domain.Origin       `json:"origin"`
	SourceRef     string              `json:"source_ref"`
	Language      string              `json:"language"`
	DerivedFromID string              `json:"derived_from_id,omitempty"`
	Relation      domain.RelationType `json:"relation,omitempty"`
	BenchmarkID   string              `json:"benchmark_id,omitempty"`
}

// Ingest fingerprints and stores one record, then rebuilds all clusters.
func (s *Service) Ingest(req IngestRequest) (*domain.Sample, []domain.Cluster, error) {
	if req.ID == "" || req.Content == "" {
		return nil, nil, fmt.Errorf("id and content are required")
	}
	if _, err := s.Store.GetSample(req.ID); err == nil {
		return nil, nil, fmt.Errorf("sample %q already exists", req.ID)
	}
	sample := &domain.Sample{
		ID:      req.ID,
		Content: req.Content,
		Provenance: domain.Provenance{
			Origin:        req.Origin,
			SourceRef:     req.SourceRef,
			Language:      defaultLanguage(req.Language),
			DerivedFromID: req.DerivedFromID,
			Relation:      req.Relation,
		},
		Fingerprint: fingerprint.Build(req.Content),
		Status:      domain.StatusActive,
		BenchmarkID: req.BenchmarkID,
	}
	s.Store.AddSample(sample)
	clusters, err := s.RebuildClusters()
	if err != nil {
		return nil, nil, err
	}
	return sample, clusters, nil
}

// RebuildClusters recomputes every cluster from current samples and persists
// versioned results, preserving prior cluster version counters.
func (s *Service) RebuildClusters() ([]domain.Cluster, error) {
	clusters := cluster.Build(s.Store.ListSamples())
	for i := range clusters {
		s.Store.UpsertCluster(&clusters[i])
	}
	return s.Store.ListClusters(), nil
}

// WithdrawResult reports the outcome of a whole-cluster withdrawal.
type WithdrawResult struct {
	Cluster       domain.Cluster        `json:"cluster"`
	Quarantined   []domain.Sample       `json:"quarantined"`
	Withdrawn     []domain.Sample       `json:"withdrawn"`
	Notifications []domain.Notification `json:"notifications"`
	Message       string                `json:"message"`
}

// WithdrawCluster isolates every member of the cluster (quarantine first,
// then withdrawal) and notifies each affected benchmark. Replacing one copy
// alone never calls this and therefore cannot clear contamination.
func (s *Service) WithdrawCluster(clusterID, actor, reason string) (*WithdrawResult, error) {
	c, ok := s.Store.GetCluster(clusterID)
	if !ok {
		return nil, fmt.Errorf("cluster %q not found", clusterID)
	}
	result := &WithdrawResult{Cluster: c}

	for _, id := range c.SampleIDs {
		q, err := s.Store.SetStatus(id, domain.StatusQuarantined, actor, reason)
		if err != nil {
			return nil, err
		}
		result.Quarantined = append(result.Quarantined, q)
	}
	for _, id := range c.SampleIDs {
		w, err := s.Store.SetStatus(id, domain.StatusWithdrawn, actor, reason)
		if err != nil {
			return nil, err
		}
		result.Withdrawn = append(result.Withdrawn, w)
	}

	msg := fmt.Sprintf(
		"cluster %s withdrawn (%d records): %s; replace individual copies is insufficient, full cluster isolated",
		clusterID, len(c.SampleIDs), reason)
	result.Notifications = s.Store.MarkBenchmarkAffected(clusterID, c.SampleIDs, msg)
	result.Message = msg

	if _, err := s.RebuildClusters(); err != nil {
		return nil, err
	}
	return result, nil
}

// ReplaceOneCopy demonstrates that swapping a single duplicate content only
// bumps that record's version; cluster contamination stays until withdrawal.
func (s *Service) ReplaceOneCopy(sampleID, newContent, actor string) (*domain.Sample, *domain.Cluster, error) {
	fp := fingerprint.Build(newContent)
	sample, err := s.Store.ReplaceContent(sampleID, newContent, fp, actor)
	if err != nil {
		return nil, nil, err
	}
	clusters, err := s.RebuildClusters()
	if err != nil {
		return nil, nil, err
	}
	var affected *domain.Cluster
	for i := range clusters {
		for _, id := range clusters[i].SampleIDs {
			if id == sampleID {
				c := clusters[i]
				affected = &c
			}
		}
	}
	return &sample, affected, nil
}

func defaultLanguage(lang string) string {
	if lang == "" {
		return "en"
	}
	return lang
}
