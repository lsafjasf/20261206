package datacard

import (
	"fmt"
	"sort"
	"sync"
	"time"
)

type Service struct {
	seed      *Seed
	statePath string
	now       func() time.Time
	mu        sync.Mutex
	archive   Archive
}

func NewService(seed *Seed, statePath string, now func() time.Time) (*Service, error) {
	if now == nil {
		now = time.Now
	}
	archive, err := LoadArchive(statePath)
	if err != nil {
		return nil, err
	}
	service := &Service{seed: seed, statePath: statePath, now: now, archive: *archive}
	service.bootstrapLocked()
	if err := service.persistLocked(); err != nil {
		return nil, fmt.Errorf("initialize archive: %w", err)
	}
	return service, nil
}

func (s *Service) Now() time.Time {
	return s.now()
}

func (s *Service) persistLocked() error {
	s.archive.UpdatedAt = s.now()
	return SaveArchive(s.statePath, &s.archive)
}

func (s *Service) bootstrapLocked() {
	normalizeArchive(&s.archive)
	if len(s.archive.Datasets) == 0 {
		for _, dataset := range s.seed.Schema.Datasets {
			s.archive.Datasets[dataset.Dataset] = CloneDatasetSeed(dataset)
		}
	}
	for _, dataset := range s.archive.Datasets {
		for _, version := range dataset.Versions {
			key := CardKey(dataset.Dataset, version.Version)
			if _, exists := s.archive.Cards[key]; exists {
				continue
			}
			generation := s.archive.CardGenerations[key]
			if generation == 0 {
				generation = 1
				s.archive.CardGenerations[key] = generation
			}
			card := BuildCard(dataset, version, generation, dataset.ActiveVersion == version.Version,
				"initial_generation", "generated", s.seed, s.now(), s.archive.Overrides)
			s.archive.Cards[key] = card
		}
	}
}

func CloneDatasetSeed(dataset DatasetSeed) DatasetSeed {
	clone := dataset
	clone.Versions = make([]SchemaVersion, len(dataset.Versions))
	for i, version := range dataset.Versions {
		clone.Versions[i] = CloneSchemaVersion(version)
	}
	return clone
}

func (s *Service) nextIDLocked(prefix string) string {
	s.archive.Counter++
	return fmt.Sprintf("%s-%06d", prefix, s.archive.Counter)
}

func (s *Service) Datasets() []DatasetSeed {
	s.mu.Lock()
	defer s.mu.Unlock()
	result := make([]DatasetSeed, 0, len(s.archive.Datasets))
	for _, dataset := range s.archive.Datasets {
		result = append(result, CloneDatasetSeed(dataset))
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Dataset < result[j].Dataset })
	return result
}

func (s *Service) Dataset(datasetName string) (DatasetSeed, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	dataset, ok := s.archive.Datasets[datasetName]
	if !ok {
		return DatasetSeed{}, NewAPIError(404, "DATASET_NOT_FOUND",
			fmt.Sprintf("dataset %q not found", datasetName))
	}
	return CloneDatasetSeed(dataset), nil
}

func (s *Service) Schema(datasetName, versionName string) (SchemaVersion, error) {
	dataset, err := s.Dataset(datasetName)
	if err != nil {
		return SchemaVersion{}, err
	}
	version, err := dataset.Version(versionName)
	if err != nil {
		return SchemaVersion{}, err
	}
	return CloneSchemaVersion(*version), nil
}

func (s *Service) Card(datasetName, versionName string) (DataCard, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := CardKey(datasetName, versionName)
	card, ok := s.archive.Cards[key]
	if !ok {
		if _, _, err := s.requireVersionLocked(datasetName, versionName); err != nil {
			return DataCard{}, err
		}
		return DataCard{}, NewAPIError(404, "CARD_NOT_FOUND", fmt.Sprintf("card %q not found", key))
	}
	return card, nil
}

func (s *Service) Cards(datasetName string) []DataCard {
	s.mu.Lock()
	defer s.mu.Unlock()
	result := []DataCard{}
	for key, card := range s.archive.Cards {
		if datasetName != "" && card.Dataset != datasetName {
			continue
		}
		_ = key
		result = append(result, card)
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Dataset != result[j].Dataset {
			return result[i].Dataset < result[j].Dataset
		}
		return result[i].SchemaVersion < result[j].SchemaVersion
	})
	return result
}

func (s *Service) Diff(datasetName, fromVersion, toVersion string) (SchemaDiff, error) {
	from, err := s.Schema(datasetName, fromVersion)
	if err != nil {
		return SchemaDiff{}, err
	}
	to, err := s.Schema(datasetName, toVersion)
	if err != nil {
		return SchemaDiff{}, err
	}
	return CompareSchemas(from, to, s.now()), nil
}

func (s *Service) Revisions(datasetName, versionName, fieldName string) []SegmentRevision {
	s.mu.Lock()
	defer s.mu.Unlock()
	result := []SegmentRevision{}
	for _, revision := range s.archive.Revisions {
		if datasetName != "" && revision.Dataset != datasetName {
			continue
		}
		if versionName != "" && revision.SchemaVersion != versionName {
			continue
		}
		if fieldName != "" && revision.Field != fieldName {
			continue
		}
		result = append(result, revision)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].CreatedAt.Before(result[j].CreatedAt) })
	return result
}

func (s *Service) Events(datasetName string) []ControlEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	result := []ControlEvent{}
	for _, event := range s.archive.Events {
		if datasetName != "" && event.Dataset != datasetName {
			continue
		}
		result = append(result, event)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].CreatedAt.Before(result[j].CreatedAt) })
	return result
}

func (s *Service) MockDistribution(versionName string) (MockVersion, []AnomalyBucket) {
	s.mu.Lock()
	defer s.mu.Unlock()
	mockVersion := s.seed.Mock.Versions[versionName]
	aggregate := map[string]*AnomalyBucket{}
	total := 0
	for _, quality := range mockVersion.Fields {
		for _, anomaly := range quality.Anomalies {
			total += anomaly.Count
			item := s.seed.Mock.AnomalyCatalog[anomaly.Code]
			bucket := AnomalyBucket{
				Code:           anomaly.Code,
				Title:          item.Title,
				Severity:       item.Severity,
				Recommendation: item.Recommendation,
				Count:          anomaly.Count,
			}
			if current, ok := aggregate[anomaly.Code]; ok {
				current.Count += anomaly.Count
			} else {
				aggregate[anomaly.Code] = &bucket
			}
		}
	}
	buckets := []AnomalyBucket{}
	for _, bucket := range aggregate {
		bucket.Share = ratio(bucket.Count, total)
		buckets = append(buckets, *bucket)
	}
	sort.Slice(buckets, func(i, j int) bool {
		if buckets[i].Count != buckets[j].Count {
			return buckets[i].Count > buckets[j].Count
		}
		return buckets[i].Code < buckets[j].Code
	})
	return mockVersion, buckets
}

func (s *Service) requireVersionLocked(datasetName, versionName string) (DatasetSeed, SchemaVersion, error) {
	dataset, ok := s.archive.Datasets[datasetName]
	if !ok {
		return DatasetSeed{}, SchemaVersion{}, NewAPIError(404, "DATASET_NOT_FOUND",
			fmt.Sprintf("dataset %q not found", datasetName))
	}
	version, err := dataset.Version(versionName)
	if err != nil {
		return DatasetSeed{}, SchemaVersion{}, err
	}
	return dataset, *version, nil
}

func (s *Service) rebuildCardLocked(datasetName, versionName, reason, status string, increment bool) (DataCard, error) {
	dataset, version, err := s.requireVersionLocked(datasetName, versionName)
	if err != nil {
		return DataCard{}, err
	}
	key := CardKey(datasetName, versionName)
	generation := s.archive.CardGenerations[key]
	if increment {
		generation++
		s.archive.CardGenerations[key] = generation
	} else if generation == 0 {
		generation = 1
		s.archive.CardGenerations[key] = generation
	}
	card := BuildCard(dataset, version, generation, dataset.ActiveVersion == versionName,
		reason, status, s.seed, s.now(), s.archive.Overrides)
	s.archive.Cards[key] = card
	return card, nil
}

func (s *Service) applyActiveFlagsLocked(datasetName, activeVersion string) {
	for key, card := range s.archive.Cards {
		if card.Dataset != datasetName {
			continue
		}
		card.Active = card.SchemaVersion == activeVersion
		s.archive.Cards[key] = card
	}
}
