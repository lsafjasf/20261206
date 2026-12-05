package datacard

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

type Seed struct {
	Schema *SchemaSeed
	Mock   *MockSeed
}

func LoadSeed(seedDir string) (*Seed, error) {
	schemaBytes, err := os.ReadFile(filepath.Join(seedDir, "schemas.json"))
	if err != nil {
		return nil, fmt.Errorf("read schema seed: %w", err)
	}
	var schema SchemaSeed
	if err := json.Unmarshal(schemaBytes, &schema); err != nil {
		return nil, fmt.Errorf("parse schemas.json: %w", err)
	}
	if len(schema.Datasets) == 0 {
		return nil, fmt.Errorf("schemas.json contains no datasets")
	}

	mockBytes, err := os.ReadFile(filepath.Join(seedDir, "mock_quality.json"))
	if err != nil {
		return nil, fmt.Errorf("read mock quality seed: %w", err)
	}
	var mock MockSeed
	if err := json.Unmarshal(mockBytes, &mock); err != nil {
		return nil, fmt.Errorf("parse mock_quality.json: %w", err)
	}
	if mock.Source.RecordedAt.IsZero() {
		mock.Source.RecordedAt = mock.ObservedAt
	}
	if mock.AnomalyCatalog == nil {
		mock.AnomalyCatalog = map[string]AnomalyCatalogItem{}
	}
	for i := range schema.Datasets {
		for j := range schema.Datasets[i].Versions {
			version := &schema.Datasets[i].Versions[j]
			if version.ChangeSource.RecordedAt.IsZero() && !version.PublishedAt.IsZero() {
				version.ChangeSource.RecordedAt = version.PublishedAt
			}
		}
	}

	return &Seed{Schema: &schema, Mock: &mock}, nil
}

func (s *Seed) Dataset(dataset string) (*DatasetSeed, error) {
	for i := range s.Schema.Datasets {
		if s.Schema.Datasets[i].Dataset == dataset {
			return &s.Schema.Datasets[i], nil
		}
	}
	return nil, NewAPIError(404, "DATASET_NOT_FOUND", fmt.Sprintf("dataset %q not found", dataset))
}

func (d *DatasetSeed) Version(version string) (*SchemaVersion, error) {
	for i := range d.Versions {
		if d.Versions[i].Version == version {
			return &d.Versions[i], nil
		}
	}
	return nil, NewAPIError(404, "SCHEMA_VERSION_NOT_FOUND",
		fmt.Sprintf("schema version %q not found for dataset %q", version, d.Dataset))
}

func CardKey(dataset, version string) string {
	return dataset + "/" + version
}

func OverrideKey(dataset, version, field, segment string) string {
	return CardKey(dataset, version) + "/" + field + "/" + segment
}

func CloneSchemaVersion(version SchemaVersion) SchemaVersion {
	clone := version
	clone.Fields = append([]FieldSchema(nil), version.Fields...)
	for i := range clone.Fields {
		clone.Fields[i].Tags = append([]string(nil), version.Fields[i].Tags...)
	}
	return clone
}
