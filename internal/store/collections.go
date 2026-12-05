package store

import (
	"time"

	"datasentinel/internal/domain"
)

// UpsertCluster stores a rebuilt cluster, preserving its version counter.
func (s *Store) UpsertCluster(c *domain.Cluster) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if existing, ok := s.clusters[c.ID]; ok {
		c.Version = existing.Version + 1
	} else {
		c.Version = 1
	}
	c.UpdatedAt = s.now()
	s.clusters[c.ID] = c
}

func (s *Store) GetCluster(id string) (domain.Cluster, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	c, ok := s.clusters[id]
	if !ok {
		return domain.Cluster{}, false
	}
	return *c, true
}

func (s *Store) ListClusters() []domain.Cluster {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]domain.Cluster, 0, len(s.clusters))
	for _, c := range s.clusters {
		out = append(out, *c)
	}
	return out
}

// ClusterForSample finds the cluster containing a given sample.
func (s *Store) ClusterForSample(sampleID string) (domain.Cluster, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, c := range s.clusters {
		for _, id := range c.SampleIDs {
			if id == sampleID {
				return *c, true
			}
		}
	}
	return domain.Cluster{}, false
}

func (s *Store) AddBenchmark(b *domain.Benchmark) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.benchmarks[b.ID] = b
	s.auditf("system", "benchmark.register", b.ID, b.Name)
}

func (s *Store) ListBenchmarks() []domain.Benchmark {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]domain.Benchmark, 0, len(s.benchmarks))
	for _, b := range s.benchmarks {
		out = append(out, *b)
	}
	return out
}

// MarkBenchmarkAffected flags every benchmark referencing any of sampleIDs
// and records a withdrawal notification for its subscribers.
func (s *Store) MarkBenchmarkAffected(clusterID string, sampleIDs []string, msg string) []domain.Notification {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	referenced := make(map[string]bool, len(sampleIDs))
	for _, id := range sampleIDs {
		referenced[id] = true
	}
	var created []domain.Notification
	for _, b := range s.benchmarks {
		hit := false
		for _, id := range b.SampleIDs {
			if referenced[id] {
				hit = true
				break
			}
		}
		if !hit {
			continue
		}
		b.Affected = true
		b.LastNotifiedAt = &now
		n := domain.Notification{
			ID:          "notif-" + b.ID + "-" + clusterID,
			BenchmarkID: b.ID,
			ClusterID:   clusterID,
			SampleIDs:   append([]string(nil), sampleIDs...),
			Message:     msg,
			CreatedAt:   now,
		}
		s.notifications = append(s.notifications, n)
		created = append(created, n)
		s.auditf("system", "benchmark.notify", b.ID,
			"withdrawal notice for cluster "+clusterID)
	}
	return created
}

func (s *Store) ListNotifications() []domain.Notification {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]domain.Notification, len(s.notifications))
	copy(out, s.notifications)
	return out
}

func (s *Store) AuditLog() []AuditEntry {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]AuditEntry, len(s.audit))
	copy(out, s.audit)
	return out
}

// Snapshot is used by the exporter and must be taken under one lock so the
// exported JSON is internally consistent.
type Snapshot struct {
	Samples       []domain.Sample       `json:"samples"`
	Clusters      []domain.Cluster      `json:"clusters"`
	Benchmarks    []domain.Benchmark    `json:"benchmarks"`
	Notifications []domain.Notification `json:"notifications"`
	Audit         []AuditEntry          `json:"audit"`
	ExportedAt    time.Time             `json:"exported_at"`
}

func (s *Store) SnapshotAll() Snapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()
	snap := Snapshot{
		Samples:       make([]domain.Sample, 0, len(s.samples)),
		Clusters:      make([]domain.Cluster, 0, len(s.clusters)),
		Benchmarks:    make([]domain.Benchmark, 0, len(s.benchmarks)),
		Notifications: make([]domain.Notification, len(s.notifications)),
		Audit:         make([]AuditEntry, len(s.audit)),
		ExportedAt:    s.now(),
	}
	for _, sp := range s.samples {
		snap.Samples = append(snap.Samples, *sp)
	}
	for _, c := range s.clusters {
		snap.Clusters = append(snap.Clusters, *c)
	}
	for _, b := range s.benchmarks {
		snap.Benchmarks = append(snap.Benchmarks, *b)
	}
	copy(snap.Notifications, s.notifications)
	copy(snap.Audit, s.audit)
	return snap
}
