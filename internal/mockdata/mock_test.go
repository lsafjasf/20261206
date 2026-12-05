package mockdata

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func repoMockPath(t *testing.T) string {
	t.Helper()
	candidates := []string{"../../mock/vectors.json", "mock/vectors.json"}
	for _, p := range candidates {
		if _, err := os.Stat(p); err == nil {
			abs, _ := filepath.Abs(p)
			return abs
		}
	}
	t.Skip("mock/vectors.json fixture not found")
	return ""
}

func TestGenerateIsValidAndHeterogeneous(t *testing.T) {
	mf := Generate(40052)
	raw, err := json.Marshal(mf)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := Parse(raw)
	if err != nil {
		t.Fatalf("generated mock fails validation: %v", err)
	}
	dims := map[int]int{}
	total := 0
	for _, ds := range parsed.Datasets {
		dims[ds.Dim] += len(ds.Vectors)
		total += len(ds.Vectors)
	}
	if total != 296 {
		t.Fatalf("total vectors = %d, want 296", total)
	}
	if len(dims) != 4 || dims[8] != 108 || dims[16] != 32 || dims[32] != 144 || dims[64] != 12 {
		t.Fatalf("dimension inventory unexpected: %v", dims)
	}
	if len(parsed.Queries) != 6 {
		t.Fatalf("queries = %d, want 6", len(parsed.Queries))
	}
}

func TestLoadCommittedFixtureManifest(t *testing.T) {
	path := repoMockPath(t)
	mf, raw, manifest, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(manifest.FileSHA256) != 64 {
		t.Fatalf("file sha256 not populated: %q", manifest.FileSHA256)
	}
	if string(raw) == "" || len(mf.Datasets) != 4 {
		t.Fatal("loaded mock empty")
	}
	if got := manifest.Dimensions; len(got) != 4 || got[0] != 8 || got[3] != 64 {
		t.Fatalf("manifest dimensions = %v", got)
	}
	inv := manifest.Inventory(mf)
	if inv.TotalVectors != 296 || len(inv.Dimensions) != 4 {
		t.Fatalf("inventory = %+v", inv)
	}
	old, ok := mf.Dataset(OldSnapshotIDAlias)
	if !ok || old.Role != "old_baseline" || old.Dim != 8 {
		t.Fatalf("old dataset not found: %+v", old)
	}
}

const OldSnapshotIDAlias = "snap-old-d8"

func TestParseRejectsDimensionMismatch(t *testing.T) {
	bad := `{
  "format":"vector-mock/v1","source":"test","generatedAt":"2026-12-06T00:00:00Z","seed":1,
  "datasets":[
    {"id":"d8","role":"old_baseline","dim":8,"shardCount":1,"vectors":[
      {"id":"v1","shard":"shard-0","values":[1,2,3]}
    ]},
    {"id":"d16","role":"hetero","dim":16,"shardCount":1,"vectors":[
      {"id":"v2","shard":"shard-0","values":[1,2,3,4,5,6,7,8,9,10,11,12,13,14,15,16]}
    ]}
  ],
  "queries":[]
}`
	if _, err := Parse([]byte(bad)); err == nil {
		t.Fatal("expected validation error for vector dim mismatch")
	}
}

func TestWriteAndReloadRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "vectors.json")
	mf := Generate(123)
	if err := WriteJSON(path, mf); err != nil {
		t.Fatal(err)
	}
	loaded, _, _, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Seed != 123 || len(loaded.Queries) != len(mf.Queries) {
		t.Fatal("round-trip mismatch")
	}
}
