package mockdata

import (
	"math"
	"time"

	"vectormigrate/internal/vector"
)

// MockGeneratedAt is the fixed fixture timestamp so generated mock files are
// reproducible across runs.
var MockGeneratedAt = time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)

// ShardIDs returns stable logical shard identifiers shard-0 .. shard-(n-1).
func ShardIDs(n int) []string {
	ids := make([]string, n)
	for i := range ids {
		ids[i] = "shard-" + itoa(i)
	}
	return ids
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}

// Generate builds the local mock fixture. The fixture deliberately contains
// snapshots of several dimensions (8, 16, 32, 64); the old index is bound to
// the 8d baseline and the expanded new index to the 32d snapshot.
func Generate(seed int64) *MockFile {
	mf := &MockFile{
		Format:      "vector-mock/v1",
		Source:      "local_mock:mock/vectors.json",
		GeneratedAt: MockGeneratedAt,
		Seed:        seed,
	}

	mf.Datasets = []Dataset{
		genDataset(seed, DatasetSpec{
			ID: "snap-old-d8", Label: "legacy embedding 8d (old index snapshot)",
			Role: "old_baseline", Dim: 8, ShardCount: 6, PerShard: 18, Prefix: "vec-old-d8",
		}),
		genDataset(seed, DatasetSpec{
			ID: "snap-feed-d16", Label: "secondary feed 16d (heterogeneous read)",
			Role: "hetero_feed", Dim: 16, ShardCount: 4, PerShard: 8, Prefix: "vec-feed-d16",
		}),
		genDataset(seed, DatasetSpec{
			ID: "snap-new-d32", Label: "expanded embedding 32d (new index snapshot)",
			Role: "new_expansion", Dim: 32, ShardCount: 6, PerShard: 24, Prefix: "vec-new-d32",
		}),
		genDataset(seed, DatasetSpec{
			ID: "snap-probe-d64", Label: "high-dimensional probe 64d",
			Role: "hetero_probe", Dim: 64, ShardCount: 2, PerShard: 6, Prefix: "vec-probe-d64",
		}),
	}

	oldDS := mf.Datasets[0]
	newDS := mf.Datasets[2]
	feedDS := mf.Datasets[1]
	probeDS := mf.Datasets[3]

	mf.Queries = []QuerySpec{
		genQuery(seed+101, "q-old-d8-01", "matched_old", "v1", oldDS, "shard-0", 0),
		genQuery(seed+102, "q-old-d8-02", "matched_old", "v1", oldDS, "shard-3", 7),
		genQuery(seed+201, "q-new-d32-01", "matched_new", "v2", newDS, "shard-1", 0),
		genQuery(seed+202, "q-new-d32-02", "matched_new", "v2", newDS, "shard-4", 11),
		genQuery(seed+301, "q-feed-d16", "dimension_probe", "", feedDS, "shard-0", 0),
		genQuery(seed+401, "q-probe-d64", "dimension_probe", "", probeDS, "shard-1", 2),
	}
	return mf
}

// DatasetSpec configures deterministic dataset generation.
type DatasetSpec struct {
	ID         string
	Label      string
	Role       string
	Dim        int
	ShardCount int
	PerShard   int
	Prefix     string
}

func genDataset(seed int64, spec DatasetSpec) Dataset {
	rng := vector.NewRNG(seed*1000 + int64(spec.Dim*37+spec.ShardCount))
	ds := Dataset{
		ID:         spec.ID,
		Label:      spec.Label,
		Role:       spec.Role,
		Dim:        spec.Dim,
		ShardCount: spec.ShardCount,
	}
	seq := 0
	for _, shard := range ShardIDs(spec.ShardCount) {
		for n := 0; n < spec.PerShard; n++ {
			seq++
			values := make([]float64, spec.Dim)
			for i := range values {
				values[i] = rng.Floatn(-1, 1)
			}
			normalize(values)
			ds.Vectors = append(ds.Vectors, VectorRecord{
				ID:     spec.Prefix + "-" + pad4(seq),
				Shard:  shard,
				Values: values,
			})
		}
	}
	return ds
}

func genQuery(seed int64, id, kind, target string, ds Dataset, shard string, offset int) QuerySpec {
	records := ds.VectorsForShard(shard)
	base := records[offset%len(records)].Values
	rng := vector.NewRNG(seed)
	values := make([]float64, len(base))
	copy(values, base)
	for i := range values {
		values[i] += rng.Floatn(-0.06, 0.06)
	}
	normalize(values)
	return QuerySpec{ID: id, Kind: kind, Dim: ds.Dim, Values: values, TargetVersion: target}
}

func normalize(v []float64) {
	var norm float64
	for _, x := range v {
		norm += x * x
	}
	if norm == 0 {
		return
	}
	scale := 1 / math.Sqrt(norm)
	for i := range v {
		v[i] = math.Round(v[i]*scale*1e6) / 1e6
	}
}

func pad4(n int) string {
	s := itoa(n)
	for len(s) < 4 {
		s = "0" + s
	}
	return s
}
