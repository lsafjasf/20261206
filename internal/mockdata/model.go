// Package mockdata reads the local vector mock fixture. The fixture carries
// several source snapshots with different embedding dimensions; every index
// and every pre-expansion query result is bound to one of these snapshots.
package mockdata

import "time"

// MockFile is the top-level mock/vectors.json document.
type MockFile struct {
	Format      string      `json:"format"`
	Source      string      `json:"source"`
	GeneratedAt time.Time   `json:"generatedAt"`
	Seed        int64       `json:"seed"`
	Datasets    []Dataset   `json:"datasets"`
	Queries     []QuerySpec `json:"queries"`
}

// Dataset is one source snapshot: a set of vectors sharing one dimension and
// one logical shard layout.
type Dataset struct {
	ID         string         `json:"id"`
	Label      string         `json:"label"`
	Role       string         `json:"role"`
	Dim        int            `json:"dim"`
	ShardCount int            `json:"shardCount"`
	Vectors    []VectorRecord `json:"vectors"`
}

// VectorRecord is one mock vector. Shard is the logical migration unit.
type VectorRecord struct {
	ID     string    `json:"id"`
	Shard  string    `json:"shard"`
	Values []float64 `json:"values"`
}

// QuerySpec is a reproducible query vector drawn from the mock workload.
type QuerySpec struct {
	ID            string    `json:"id"`
	Kind          string    `json:"kind"`
	Dim           int       `json:"dim"`
	Values        []float64 `json:"values"`
	TargetVersion string    `json:"targetVersion,omitempty"`
}

// SnapshotBinding is the immutable source-snapshot identity attached to an
// index build and to every query result. It lets a reviewer prove which mock
// snapshot a pre-expansion result was computed from.
type SnapshotBinding struct {
	ID            string    `json:"id"`
	Label         string    `json:"label"`
	Role          string    `json:"role"`
	SourcePath    string    `json:"sourcePath"`
	SourceRef     string    `json:"sourceRef"`
	FileSHA256    string    `json:"fileSha256"`
	DatasetSHA256 string    `json:"datasetSha256,omitempty"`
	Dim           int       `json:"dim"`
	ShardCount    int       `json:"shardCount"`
	VectorCount   int       `json:"vectorCount"`
	GeneratedAt   time.Time `json:"generatedAt"`
}

// FileManifest describes the loaded mock file as a whole.
type FileManifest struct {
	SourcePath   string            `json:"sourcePath"`
	SourceRef    string            `json:"source"`
	FileSHA256   string            `json:"fileSha256"`
	GeneratedAt  time.Time         `json:"generatedAt"`
	Seed         int64             `json:"seed"`
	DatasetCount int               `json:"datasetCount"`
	TotalVectors int               `json:"totalVectors"`
	Dimensions   []int             `json:"dimensions"`
	Datasets     []SnapshotBinding `json:"datasets"`
}

// Inventory is the dimension/role summary used by the index comparison.
type Inventory struct {
	Dimensions   []DimensionInfo `json:"dimensions"`
	TotalVectors int             `json:"totalVectors"`
	DatasetCount int             `json:"datasetCount"`
}

// DimensionInfo summarizes all mock vectors of one dimension.
type DimensionInfo struct {
	Dim         int      `json:"dim"`
	VectorCount int      `json:"vectorCount"`
	DatasetIDs  []string `json:"datasetIds"`
	ShardCount  int      `json:"shardCount"`
}

// Dataset returns the dataset with the given id.
func (m *MockFile) Dataset(id string) (*Dataset, bool) {
	for i := range m.Datasets {
		if m.Datasets[i].ID == id {
			return &m.Datasets[i], true
		}
	}
	return nil, false
}

// Query returns the query spec with the given id.
func (m *MockFile) Query(id string) (*QuerySpec, bool) {
	for i := range m.Queries {
		if m.Queries[i].ID == id {
			return &m.Queries[i], true
		}
	}
	return nil, false
}

// VectorsForShard returns the records of ds belonging to shardID.
func (d *Dataset) VectorsForShard(shardID string) []VectorRecord {
	out := make([]VectorRecord, 0)
	for _, rec := range d.Vectors {
		if rec.Shard == shardID {
			out = append(out, rec)
		}
	}
	return out
}
