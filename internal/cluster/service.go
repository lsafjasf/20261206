// Package cluster implements the process-driven intake pipeline that forms
// duplicate clusters from semantic fingerprints and source relationships,
// preserves language/permission variants, versions every cluster change and
// persists clusters together with the original sample mapping as JSON.
package cluster

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"

	"dedupcluster/internal/model"
	"dedupcluster/internal/store"
)

// Persisted file names.
const (
	SamplesFile  = "samples.json"
	ClustersFile = "clusters.json"
)

// Domain sentinel errors (the API maps them to HTTP status codes).
var (
	ErrDuplicateID     = errors.New("cluster: sample id already exists with different content")
	ErrClusterNotFound = errors.New("cluster: cluster not found")
	ErrSampleNotFound  = errors.New("cluster: sample not found")
	ErrMemberNotFound  = errors.New("cluster: member not found in cluster")
	ErrUnknownAction   = errors.New("cluster: unknown decision action")
	ErrNoSplitTarget   = errors.New("cluster: no non-primary variant group to split")
	ErrInvalidIngest   = errors.New("cluster: invalid intake request")
)

type samplesFile struct {
	Samples []model.Sample `json:"samples"`
}

type clustersFile struct {
	NextClusterSeq int                  `json:"nextClusterSeq"`
	Clusters       []model.Cluster      `json:"clusters"`
	Mappings       []model.MappingEntry `json:"mappings"`
}

// Option configures a Service.
type Option func(*Service)

// WithClock injects a deterministic clock.
func WithClock(now func() time.Time) Option {
	return func(s *Service) { s.now = now }
}

// Service is the concurrency-safe clustering core.
type Service struct {
	mu         sync.Mutex
	st         *store.Store
	now        func() time.Time
	samples    map[string]*model.Sample
	clusters   map[string]*model.Cluster
	mappings   map[string]model.MappingEntry
	clusterSeq int
}

// New loads persisted state from st (missing files start empty).
func New(st *store.Store, opts ...Option) (*Service, error) {
	s := &Service{
		st:       st,
		now:      time.Now,
		samples:  make(map[string]*model.Sample),
		clusters: make(map[string]*model.Cluster),
		mappings: make(map[string]model.MappingEntry),
	}
	for _, opt := range opts {
		opt(s)
	}

	var sf samplesFile
	if err := st.ReadJSON(SamplesFile, &sf); err != nil {
		if !errors.Is(err, store.ErrNotFound) {
			return nil, err
		}
	} else {
		for i := range sf.Samples {
			smp := sf.Samples[i]
			s.samples[smp.ID] = &smp
		}
	}

	var cf clustersFile
	if err := st.ReadJSON(ClustersFile, &cf); err != nil {
		if !errors.Is(err, store.ErrNotFound) {
			return nil, err
		}
	} else {
		s.clusterSeq = cf.NextClusterSeq
		for i := range cf.Clusters {
			c := cf.Clusters[i]
			s.clusters[c.ID] = &c
		}
		for i := range cf.Mappings {
			m := cf.Mappings[i]
			s.mappings[m.SampleID] = m
		}
		// Reconcile mappings from cluster membership so a partially written
		// or hand-edited mapping file can never drift from the clusters.
		for _, c := range s.clusters {
			s.syncMappingsLocked(c)
		}
	}
	return s, nil
}

func (s *Service) newClusterIDLocked() string {
	s.clusterSeq++
	return fmt.Sprintf("clu-%04d", s.clusterSeq)
}

// persistLocked writes both aggregate files atomically. Caller holds mu.
func (s *Service) persistLocked() error {
	samples := make([]model.Sample, 0, len(s.samples))
	for _, smp := range s.samples {
		samples = append(samples, *smp)
	}
	sort.Slice(samples, func(i, j int) bool { return samples[i].ID < samples[j].ID })
	if err := s.st.WriteJSONAtomic(SamplesFile, samplesFile{Samples: samples}); err != nil {
		return err
	}

	clusters := make([]model.Cluster, 0, len(s.clusters))
	for _, c := range s.clusters {
		clusters = append(clusters, *c)
	}
	sort.Slice(clusters, func(i, j int) bool { return clusters[i].ID < clusters[j].ID })

	mappings := make([]model.MappingEntry, 0, len(s.mappings))
	for _, m := range s.mappings {
		mappings = append(mappings, m)
	}
	sort.Slice(mappings, func(i, j int) bool { return mappings[i].SampleID < mappings[j].SampleID })

	cf := clustersFile{NextClusterSeq: s.clusterSeq, Clusters: clusters, Mappings: mappings}
	return s.st.WriteJSONAtomic(ClustersFile, cf)
}

// syncMappingsLocked rebuilds mapping entries for every member of c.
// Caller holds mu.
func (s *Service) syncMappingsLocked(c *model.Cluster) {
	for _, m := range c.Members {
		repID := m.SampleID
		for _, g := range c.Groups {
			if g.Key == m.VariantKey {
				repID = g.RepresentativeID
				break
			}
		}
		s.mappings[m.SampleID] = model.MappingEntry{
			SampleID:         m.SampleID,
			ClusterID:        c.ID,
			VariantKey:       m.VariantKey,
			Lang:             m.Lang,
			Perms:            append([]string{}, m.Perms...),
			Role:             m.Role,
			Disposition:      m.Disposition,
			Reason:           m.Reason,
			RepresentativeID: repID,
			ClusterVersion:   c.Version,
			UpdatedAt:        s.now(),
		}
	}
}

// cloneViaJSON returns a deep copy through the JSON shape (all domain types
// carry JSON tags and time values round-trip).
func cloneViaJSON[T any](in T) T {
	raw, err := json.Marshal(in)
	if err != nil {
		var zero T
		return zero
	}
	var out T
	_ = json.Unmarshal(raw, &out)
	return out
}

// GetSample returns a deep copy of one sample.
func (s *Service) GetSample(id string) (*model.Sample, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	smp, ok := s.samples[id]
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrSampleNotFound, id)
	}
	cp := cloneViaJSON(*smp)
	return &cp, nil
}

// GetCluster returns a deep copy of one cluster.
func (s *Service) GetCluster(id string) (*model.Cluster, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.clusters[id]
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrClusterNotFound, id)
	}
	cp := cloneViaJSON(*c)
	return &cp, nil
}

// ListClusters returns deep copies of all clusters sorted by ID.
func (s *Service) ListClusters() []model.Cluster {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]model.Cluster, 0, len(s.clusters))
	for _, c := range s.clusters {
		out = append(out, cloneViaJSON(*c))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// Mapping returns the persisted original-sample mapping index.
func (s *Service) Mapping() []model.MappingEntry {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]model.MappingEntry, 0, len(s.mappings))
	for _, m := range s.mappings {
		m.Perms = append([]string{}, m.Perms...)
		out = append(out, m)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].SampleID < out[j].SampleID })
	return out
}

// EvalItem is one retained representative per variant group: the deduplicated
// evaluation set. Every language/permission variant contributes exactly one.
type EvalItem struct {
	Sample         model.Sample     `json:"sample"`
	ClusterID      string           `json:"clusterId"`
	VariantKey     string           `json:"variantKey"`
	Role           model.MemberRole `json:"role"`
	ClusterVersion int              `json:"clusterVersion"`
}

// EvalSet returns one representative sample per variant group across clusters.
func (s *Service) EvalSet() []EvalItem {
	s.mu.Lock()
	defer s.mu.Unlock()
	clusters := make([]*model.Cluster, 0, len(s.clusters))
	for _, c := range s.clusters {
		clusters = append(clusters, c)
	}
	sort.Slice(clusters, func(i, j int) bool { return clusters[i].ID < clusters[j].ID })
	items := make([]EvalItem, 0)
	for _, c := range clusters {
		groups := append([]model.VariantGroup{}, c.Groups...)
		sort.Slice(groups, func(i, j int) bool { return groups[i].Key < groups[j].Key })
		for _, g := range groups {
			if g.SplitOut {
				continue // moved to a split cluster
			}
			rep, ok := s.samples[g.RepresentativeID]
			if !ok {
				continue
			}
			role := model.RoleRepresentative
			if g.Key != c.PrimaryKey {
				role = model.RoleVariantRepresentative
			}
			items = append(items, EvalItem{
				Sample:         cloneViaJSON(*rep),
				ClusterID:      c.ID,
				VariantKey:     g.Key,
				Role:           role,
				ClusterVersion: c.Version,
			})
		}
	}
	return items
}

// Stats is the cluster/pipeline summary used by the status dashboard.
type Stats struct {
	SamplesTotal       int            `json:"samplesTotal"`
	SamplesByStage     map[string]int `json:"samplesByStage"`
	ClustersTotal      int            `json:"clustersTotal"`
	ClustersByStatus   map[string]int `json:"clustersByStatus"`
	VariantGroupsTotal int            `json:"variantGroupsTotal"`
	RetainedTotal      int            `json:"retainedTotal"`
	ExcludedTotal      int            `json:"excludedTotal"`
	ByLang             map[string]int `json:"byLang"`
	ByPerm             map[string]int `json:"byPerms"`
	DuplicateRate      float64        `json:"duplicateRate"`
}

// Stats computes current aggregate statistics.
func (s *Service) Stats() Stats {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := Stats{
		SamplesByStage:   map[string]int{},
		ClustersByStatus: map[string]int{},
		ByLang:           map[string]int{},
		ByPerm:           map[string]int{},
	}
	for _, smp := range s.samples {
		st.SamplesTotal++
		st.SamplesByStage[string(smp.Stage)]++
	}
	for _, c := range s.clusters {
		st.ClustersTotal++
		st.ClustersByStatus[string(c.Status)]++
		for _, g := range c.Groups {
			if g.SplitOut {
				continue
			}
			st.VariantGroupsTotal++
			st.RetainedTotal++
			st.ByLang[g.Lang]++
			for _, p := range g.Perms {
				st.ByPerm[p]++
			}
		}
	}
	for _, m := range s.mappings {
		if m.Disposition == model.DispExcluded {
			st.ExcludedTotal++
		}
	}
	if st.SamplesTotal > 0 {
		st.DuplicateRate = float64(st.ExcludedTotal) / float64(st.SamplesTotal)
	}
	return st
}
