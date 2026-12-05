package index

import (
	"os"
	"testing"
	"time"

	"vectormigrate/internal/mockdata"
)

func loadFixture(t *testing.T) *mockdata.MockFile {
	t.Helper()
	for _, p := range []string{"../../mock/vectors.json", "mock/vectors.json"} {
		if _, err := os.Stat(p); err == nil {
			mf, _, _, err := mockdata.Load(p)
			if err != nil {
				t.Fatal(err)
			}
			return mf
		}
	}
	t.Skip("mock fixture missing")
	return nil
}

func bindings(t *testing.T, mf *mockdata.MockFile) (mockdata.SnapshotBinding, mockdata.SnapshotBinding) {
	t.Helper()
	_, _, manifest, err := mockdata.Load("../../mock/vectors.json")
	if err != nil {
		// fallback for alternate cwd
		_, _, manifest, err = mockdata.Load("mock/vectors.json")
		if err != nil {
			t.Fatal(err)
		}
	}
	var oldB, newB mockdata.SnapshotBinding
	for _, b := range manifest.Datasets {
		switch b.ID {
		case "snap-old-d8":
			oldB = b
		case "snap-new-d32":
			newB = b
		}
	}
	return oldB, newB
}

func TestOldIndexSearchBindsAndRanks(t *testing.T) {
	mf := loadFixture(t)
	oldDS, _ := mf.Dataset("snap-old-d8")
	oldB, _ := bindings(t, mf)
	idx := NewIndex(OldName, V1, "legacy", oldDS, oldB, 20, true, time.Now())
	if idx.Dim != 8 || idx.TotalCapacity() != 120 || idx.VectorCount() != 108 {
		t.Fatalf("unexpected old index: dim=%d cap=%d vectors=%d", idx.Dim, idx.TotalCapacity(), idx.VectorCount())
	}
	q, ok := mf.Query("q-old-d8-01")
	if !ok {
		t.Fatal("query spec missing")
	}
	matches, err := idx.Search(q.Values, 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) != 3 || matches[0].ID != "vec-old-d8-0001" {
		t.Fatalf("unexpected top matches: %+v", matches)
	}
	if matches[0].Score < 0.99 {
		t.Fatalf("expected near-exact top score, got %.4f", matches[0].Score)
	}
	if _, err := idx.Search(make([]float64, 32), 3); err == nil {
		t.Fatal("dim mismatch must error")
	}
}

func TestNewIndexStagedLoadAndCapacity(t *testing.T) {
	mf := loadFixture(t)
	newDS, _ := mf.Dataset("snap-new-d32")
	_, newB := bindings(t, mf)
	idx := NewIndex(NewName, V2, "expanded", newDS, newB, 4096, false, time.Now())
	if idx.VectorCount() != 0 || idx.TotalCapacity() != 24576 {
		t.Fatalf("new index should start empty: vectors=%d cap=%d", idx.VectorCount(), idx.TotalCapacity())
	}
	records := newDS.VectorsForShard("shard-2")
	if err := idx.LoadShard("shard-2", records); err != nil {
		t.Fatal(err)
	}
	if got := idx.ShardVectorCount("shard-2"); got != 24 || idx.VectorCount() != 24 {
		t.Fatalf("staged load failed: shard2=%d total=%d", got, idx.VectorCount())
	}
	if err := idx.LoadShard("shard-99", records); err == nil {
		t.Fatal("unknown shard must error")
	}
	big := make([]mockdata.VectorRecord, 4097)
	for i := range big {
		big[i] = mockdata.VectorRecord{ID: "x", Shard: "shard-0", Values: make([]float64, 32)}
	}
	if err := idx.LoadShard("shard-0", big); err == nil {
		t.Fatal("capacity overflow must error")
	}
}

func TestRouterPublishesSingleVersionAtomically(t *testing.T) {
	r := NewRouter(RouteTable{ActiveVersion: V1, ActiveIndex: OldName, Routes: RouteAll([]string{"shard-0"}, V1)})
	if r.ActiveVersion() != V1 {
		t.Fatal("initial active must be v1")
	}
	r.Publish(RouteTable{ActiveVersion: V2, ActiveIndex: NewName, Routes: RouteAll([]string{"shard-0"}, V2)})
	if got := r.Current(); got.ActiveVersion != V2 || got.Routes["shard-0"] != V2 {
		t.Fatalf("publish failed: %+v", got)
	}
}
