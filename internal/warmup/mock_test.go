package warmup

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadSnapshotAcceptsTopLevelArrayAliases(t *testing.T) {
	path := filepath.Join(t.TempDir(), "access.json")
	data := `[
	  {"key":"alpha","hits":120,"latency_ms":30,"source":"search"},
	  {"query":"beta","access_count":20,"latency":100}
	]`
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	snapshot, err := LoadSnapshot(path)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.WindowHours != 24 {
		t.Fatalf("default window = %v", snapshot.WindowHours)
	}
	if len(snapshot.Records) != 2 {
		t.Fatalf("records = %d", len(snapshot.Records))
	}
	if snapshot.Records[0].Query != "alpha" || snapshot.Records[0].RequestCount != 120 {
		t.Fatalf("first record = %+v", snapshot.Records[0])
	}
	if snapshot.Records[0].CacheableRatio != 1 {
		t.Fatalf("default cacheable ratio = %v", snapshot.Records[0].CacheableRatio)
	}
	if snapshot.Records[1].Source == "" {
		t.Fatal("fallback source is empty")
	}
}

func TestLoadSnapshotRejectsDuplicateQueries(t *testing.T) {
	path := filepath.Join(t.TempDir(), "access.json")
	data := `{"queries":[
	  {"query":"same","request_count":1,"avg_latency_ms":10},
	  {"query":"same","request_count":2,"avg_latency_ms":20}
	]}`
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadSnapshot(path); err == nil {
		t.Fatal("expected duplicate query error")
	}
}
