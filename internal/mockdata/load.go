package mockdata

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"vectormigrate/internal/hashx"
)

// Load reads and validates the local mock fixture at path and builds its
// file manifest. The raw bytes are hashed so results can be bound to the
// exact source snapshot used by a run.
func Load(path string) (*MockFile, []byte, FileManifest, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, FileManifest{}, fmt.Errorf("read mock %s: %w", path, err)
	}
	mf, err := Parse(raw)
	if err != nil {
		return nil, raw, FileManifest{}, err
	}
	manifest, err := BuildManifest(path, raw, mf)
	if err != nil {
		return nil, raw, FileManifest{}, err
	}
	return mf, raw, manifest, nil
}

// Parse decodes and validates mock bytes.
func Parse(raw []byte) (*MockFile, error) {
	var mf MockFile
	if err := json.Unmarshal(raw, &mf); err != nil {
		return nil, fmt.Errorf("parse mock json: %w", err)
	}
	if len(mf.Datasets) == 0 {
		return nil, fmt.Errorf("mock contains no datasets")
	}
	seenDims := map[int]bool{}
	for di := range mf.Datasets {
		ds := &mf.Datasets[di]
		if ds.ID == "" {
			return nil, fmt.Errorf("dataset %d has empty id", di)
		}
		if ds.Dim <= 0 {
			return nil, fmt.Errorf("dataset %s has invalid dim %d", ds.ID, ds.Dim)
		}
		if ds.ShardCount <= 0 {
			return nil, fmt.Errorf("dataset %s has invalid shardCount", ds.ID)
		}
		seenDims[ds.Dim] = true
		validShards := map[string]bool{}
		for _, id := range ShardIDs(ds.ShardCount) {
			validShards[id] = true
		}
		ids := map[string]bool{}
		for vi := range ds.Vectors {
			rec := &ds.Vectors[vi]
			if rec.ID == "" {
				return nil, fmt.Errorf("dataset %s vector %d has empty id", ds.ID, vi)
			}
			if ids[rec.ID] {
				return nil, fmt.Errorf("duplicate vector id %s", rec.ID)
			}
			ids[rec.ID] = true
			if len(rec.Values) != ds.Dim {
				return nil, fmt.Errorf("vector %s dim=%d but dataset %s dim=%d",
					rec.ID, len(rec.Values), ds.ID, ds.Dim)
			}
			if !validShards[rec.Shard] {
				return nil, fmt.Errorf("vector %s references unknown shard %q", rec.ID, rec.Shard)
			}
		}
	}
	for qi := range mf.Queries {
		q := &mf.Queries[qi]
		if q.ID == "" || len(q.Values) == 0 {
			return nil, fmt.Errorf("query %d is invalid", qi)
		}
		if q.Dim != len(q.Values) {
			return nil, fmt.Errorf("query %s dim=%d values=%d", q.ID, q.Dim, len(q.Values))
		}
	}
	if len(seenDims) < 2 {
		return nil, fmt.Errorf("mock must contain vectors of at least two dimensions, got %v", sortedKeys(seenDims))
	}
	return &mf, nil
}

func sortedKeys(m map[int]bool) []int {
	out := make([]int, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Ints(out)
	return out
}

// BuildManifest computes checksums and the dimension inventory.
func BuildManifest(path string, raw []byte, mf *MockFile) (FileManifest, error) {
	abs, _ := filepath.Abs(path)
	manifest := FileManifest{
		SourcePath:   abs,
		SourceRef:    mf.Source,
		FileSHA256:   hashx.SHA256Hex(raw),
		GeneratedAt:  mf.GeneratedAt,
		Seed:         mf.Seed,
		DatasetCount: len(mf.Datasets),
	}
	dimVectors := map[int]int{}
	dimDatasets := map[int][]string{}
	dimShards := map[int]map[string]bool{}
	for _, ds := range mf.Datasets {
		canonical, err := json.Marshal(ds)
		if err != nil {
			return FileManifest{}, err
		}
		binding := SnapshotBinding{
			ID:            ds.ID,
			Label:         ds.Label,
			Role:          ds.Role,
			SourcePath:    abs,
			SourceRef:     mf.Source,
			FileSHA256:    manifest.FileSHA256,
			DatasetSHA256: hashx.SHA256Hex(canonical),
			Dim:           ds.Dim,
			ShardCount:    ds.ShardCount,
			VectorCount:   len(ds.Vectors),
			GeneratedAt:   mf.GeneratedAt,
		}
		manifest.Datasets = append(manifest.Datasets, binding)
		manifest.TotalVectors += len(ds.Vectors)
		dimVectors[ds.Dim] += len(ds.Vectors)
		dimDatasets[ds.Dim] = append(dimDatasets[ds.Dim], ds.ID)
		if dimShards[ds.Dim] == nil {
			dimShards[ds.Dim] = map[string]bool{}
		}
		for _, rec := range ds.Vectors {
			dimShards[ds.Dim][rec.Shard] = true
		}
	}
	manifest.Dimensions = make([]int, 0, len(dimVectors))
	for dim := range dimVectors {
		manifest.Dimensions = append(manifest.Dimensions, dim)
	}
	sort.Ints(manifest.Dimensions)
	return manifest, nil
}

// Inventory builds the per-dimension summary.
func (m FileManifest) Inventory(mf *MockFile) Inventory {
	inv := Inventory{DatasetCount: len(m.Datasets), TotalVectors: m.TotalVectors}
	byDim := map[int]*DimensionInfo{}
	for _, b := range m.Datasets {
		info, ok := byDim[b.Dim]
		if !ok {
			info = &DimensionInfo{Dim: b.Dim}
			byDim[b.Dim] = info
		}
		info.VectorCount += b.VectorCount
		info.DatasetIDs = append(info.DatasetIDs, b.ID)
	}
	for _, ds := range mf.Datasets {
		if info, ok := byDim[ds.Dim]; ok {
			info.ShardCount = maxInt(info.ShardCount, ds.ShardCount)
		}
	}
	inv.Dimensions = inv.Dimensions[:0]
	for _, dim := range m.Dimensions {
		inv.Dimensions = append(inv.Dimensions, *byDim[dim])
	}
	return inv
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// WriteJSON writes mf as indented JSON to path (used by the mock generator).
func WriteJSON(path string, mf *MockFile) error {
	data, err := json.MarshalIndent(mf, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}
