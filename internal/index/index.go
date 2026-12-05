// Package index models the old and new vector indexes and the atomic router
// that guarantees a query observes exactly one index version.
package index

import (
	"fmt"
	"time"

	"vectormigrate/internal/mockdata"
	"vectormigrate/internal/vector"
)

// Version identifies an index generation.
type Version string

const (
	// V1 is the legacy, capacity-constrained serving index.
	V1 Version = "v1"
	// V2 is the expanded target index.
	V2 Version = "v2"
)

const (
	// OldName is the old index name.
	OldName = "idx-old"
	// NewName is the expanded index name.
	NewName = "idx-new"
)

// Shard is one logical shard inside an index.
type Shard struct {
	ID       string
	Capacity int
	Records  []mockdata.VectorRecord
}

// Index is a single-version, single-dimension vector index.
type Index struct {
	Name          string
	Version       Version
	Generation    string
	Dim           int
	ShardCapacity int
	CreatedAt     time.Time
	Binding       mockdata.SnapshotBinding

	shardOrder []string
	shards     map[string]*Shard
}

// NewIndex creates an index with one shard per dataset shard id. If loadAll is
// true the dataset vectors are loaded immediately (the old serving index);
// otherwise shards start empty and are filled as migration batches succeed
// (the staged new index).
func NewIndex(name string, version Version, generation string, ds *mockdata.Dataset, binding mockdata.SnapshotBinding, shardCapacity int, loadAll bool, now time.Time) *Index {
	idx := &Index{
		Name:          name,
		Version:       version,
		Generation:    generation,
		Dim:           ds.Dim,
		ShardCapacity: shardCapacity,
		CreatedAt:     now,
		Binding:       binding,
		shards:        make(map[string]*Shard),
	}
	for _, id := range mockdata.ShardIDs(ds.ShardCount) {
		idx.shardOrder = append(idx.shardOrder, id)
		idx.shards[id] = &Shard{ID: id, Capacity: shardCapacity}
	}
	if loadAll {
		for _, rec := range ds.Vectors {
			if sh, ok := idx.shards[rec.Shard]; ok {
				sh.Records = append(sh.Records, rec)
			}
		}
	}
	return idx
}

// ShardIDs returns the stable shard order.
func (idx *Index) ShardIDs() []string {
	out := make([]string, len(idx.shardOrder))
	copy(out, idx.shardOrder)
	return out
}

// Shard returns a shard by id.
func (idx *Index) Shard(id string) (*Shard, bool) {
	sh, ok := idx.shards[id]
	return sh, ok
}

// LoadShard replaces the records of one shard after a successful migration.
// It enforces dimension and per-shard capacity limits.
func (idx *Index) LoadShard(shardID string, records []mockdata.VectorRecord) error {
	sh, ok := idx.shards[shardID]
	if !ok {
		return fmt.Errorf("index %s has no shard %q", idx.Name, shardID)
	}
	if len(records) > sh.Capacity {
		return fmt.Errorf("shard %s capacity exceeded: %d > %d", shardID, len(records), sh.Capacity)
	}
	for _, rec := range records {
		if len(rec.Values) != idx.Dim {
			return fmt.Errorf("shard %s vector %s dim %d != index dim %d",
				shardID, rec.ID, len(rec.Values), idx.Dim)
		}
	}
	sh.Records = append([]mockdata.VectorRecord(nil), records...)
	return nil
}

// ShardVectorCount returns the loaded vector count of a shard.
func (idx *Index) ShardVectorCount(shardID string) int {
	if sh, ok := idx.shards[shardID]; ok {
		return len(sh.Records)
	}
	return 0
}

// VectorCount returns the total loaded vectors.
func (idx *Index) VectorCount() int {
	total := 0
	for _, id := range idx.shardOrder {
		total += len(idx.shards[id].Records)
	}
	return total
}

// TotalCapacity returns the sum of per-shard capacities.
func (idx *Index) TotalCapacity() int {
	return len(idx.shardOrder) * idx.ShardCapacity
}

// ScannedVectors returns the number of vectors searched by a query.
func (idx *Index) ScannedVectors() int { return idx.VectorCount() }

// Search fans the query out to every shard of this single index version and
// merges the ranked hits. A dimension mismatch is returned to the caller; the
// router never falls back to another version.
func (idx *Index) Search(query vector.Vector, k int) ([]vector.Match, error) {
	if query.Dim() != idx.Dim {
		return nil, &vector.DimMismatchError{Got: query.Dim(), Want: idx.Dim}
	}
	items := make([]vector.RankItem, 0, idx.VectorCount())
	for _, id := range idx.shardOrder {
		for _, rec := range idx.shards[id].Records {
			items = append(items, vector.RankItem{ID: rec.ID, Shard: rec.Shard, Values: rec.Values})
		}
	}
	return vector.Rank(query, items, k)
}

// RouteAll builds a shard->version routing map.
func RouteAll(shardIDs []string, v Version) map[string]Version {
	routes := make(map[string]Version, len(shardIDs))
	for _, id := range shardIDs {
		routes[id] = v
	}
	return routes
}
