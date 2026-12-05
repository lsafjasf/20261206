package demo

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"tooltrace/internal/app"
	"tooltrace/internal/provenance"
)

func checkRelations(snapshot provenance.Snapshot, observed Observed, failures *[]Failure, notes *[]string) {
	seen := make(map[string]int)
	for _, rel := range snapshot.Relations {
		key := rel.ResultID + "|" + rel.SourceID
		seen[key]++
		if rel.ToolVersion == "" || rel.CachePath == "" || rel.ContentDigest == "" {
			*failures = append(*failures, Failure{
				Name: "relation completeness",
				Got:  fmt.Sprintf("relation %s missing version/path/digest", key),
			})
		}
	}
	for key, count := range seen {
		if count > 1 {
			*failures = append(*failures, Failure{Name: "relation dedup", Got: fmt.Sprintf("%s appears %d times", key, count)})
		}
	}

	var hitRelation *provenance.Relation
	for i := range snapshot.Relations {
		if snapshot.Relations[i].ResultID == observed.First.ID {
			hitRelation = &snapshot.Relations[i]
		}
	}
	if hitRelation == nil {
		*failures = append(*failures, Failure{Name: "relation presence", Got: "first result has no lineage relation"})
	} else if hitRelation.Hits < 1 {
		*failures = append(*failures, Failure{Name: "relation hit count", Got: fmt.Sprintf("hits=%d", hitRelation.Hits)})
	} else {
		*notes = append(*notes, fmt.Sprintf("relation %s recorded %d cache hit(s)", observed.First.ID, hitRelation.Hits))
	}
	*notes = append(*notes, fmt.Sprintf("lineage holds %d deduplicated relation(s)", len(snapshot.Relations)))
}

func checkEvictions(snapshot provenance.Snapshot, observed Observed, paths app.Paths, failures *[]Failure, notes *[]string) {
	seen := make(map[string]int)
	for _, ev := range snapshot.Evictions {
		seen[ev.CachePath]++
		if ev.Reason == "" || ev.EvictedAt == "" {
			*failures = append(*failures, Failure{Name: "eviction completeness", Got: ev.CachePath + " missing reason/time"})
		}
	}
	for path, count := range seen {
		if count > 1 {
			*failures = append(*failures, Failure{Name: "eviction dedup", Got: fmt.Sprintf("%s appears %d times", path, count)})
		}
	}
	if len(snapshot.Evictions) == 0 {
		*failures = append(*failures, Failure{Name: "eviction recorded", Got: "no eviction in lineage snapshot"})
		return
	}

	evicted := false
	for _, ev := range snapshot.Evictions {
		if ev.ResultID == observed.EvictedID {
			evicted = true
		}
		if _, err := os.Stat(ev.CachePath); !os.IsNotExist(err) {
			*failures = append(*failures, Failure{Name: "eviction disk", Got: ev.CachePath + " still present"})
		}
	}
	if !evicted {
		*failures = append(*failures, Failure{Name: "LRU eviction", Got: observed.EvictedID + " missing from eviction list"})
	}
	*notes = append(*notes, fmt.Sprintf("lineage holds %d deduplicated eviction(s)", len(snapshot.Evictions)))
}

func checkCacheDir(paths app.Paths, snapshot provenance.Snapshot, failures *[]Failure, notes *[]string) {
	entries, err := os.ReadDir(filepath.Join(paths.CacheDir, "blobs"))
	if err != nil {
		*failures = append(*failures, Failure{Name: "cache dir", Got: err.Error()})
		return
	}
	active := 0
	for _, entry := range entries {
		if filepath.Ext(entry.Name()) != ".json" {
			continue
		}
		active++
		data, err := os.ReadFile(filepath.Join(paths.CacheDir, "blobs", entry.Name()))
		if err != nil {
			*failures = append(*failures, Failure{Name: "cache blob read", Got: err.Error()})
			continue
		}
		var envelope provenance.Envelope
		if err := json.Unmarshal(data, &envelope); err != nil {
			*failures = append(*failures, Failure{Name: "cache blob json", Got: err.Error()})
			continue
		}
		if envelope.Provenance.ToolVersion == "" || envelope.Provenance.CachePath == "" {
			*failures = append(*failures, Failure{Name: "blob provenance", Got: envelope.ID + " missing version/cache path"})
		}
	}
	evictedResultIDs := map[string]bool{}
	for _, ev := range snapshot.Evictions {
		evictedResultIDs[ev.ResultID] = true
	}
	liveRelations := 0
	for _, rel := range snapshot.Relations {
		if !evictedResultIDs[rel.ResultID] {
			liveRelations++
		}
	}
	if active != liveRelations {
		*failures = append(*failures, Failure{
			Name: "active cache vs lineage",
			Got:  fmt.Sprintf("%d blobs on disk but %d live relations in snapshot", active, liveRelations),
		})
	}
	*notes = append(*notes, fmt.Sprintf("cache directory currently holds %d active blob(s)", active))
}
