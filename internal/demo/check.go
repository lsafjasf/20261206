package demo

import (
	"encoding/json"
	"fmt"
	"os"

	"tooltrace/internal/app"
	"tooltrace/internal/provenance"
)

// Check independently reloads persisted state from disk and verifies every
// requirement against the observed scenario responses.
func Check(root string, observed Observed) ([]string, []Failure) {
	paths := app.ResolvePaths(root)
	var failures []Failure
	var notes []string

	raw, err := os.ReadFile(paths.Lineage)
	if err != nil {
		return notes, []Failure{{Name: "lineage file", Got: err.Error()}}
	}
	var snapshot provenance.Snapshot
	if err := json.Unmarshal(raw, &snapshot); err != nil {
		return notes, []Failure{{Name: "lineage json", Got: err.Error()}}
	}

	checkConflict(observed, &failures)
	checkCacheHit(observed, &failures)
	checkDegraded(observed, &failures)
	checkRelations(snapshot, observed, &failures, &notes)
	checkEvictions(snapshot, observed, paths, &failures, &notes)
	checkCacheDir(paths, snapshot, &failures, &notes)

	return notes, failures
}

func checkConflict(observed Observed, failures *[]Failure) {
	equal, err := contentEqual(observed.FirstAlt.Content, observed.SecondAlt.Content)
	if err != nil {
		*failures = append(*failures, Failure{Name: "conflict content", Got: err.Error()})
		return
	}
	if !equal {
		*failures = append(*failures, Failure{Name: "conflict content", Got: "conflict samples differ"})
	}
	if observed.FirstAlt.SourceID == observed.SecondAlt.SourceID {
		*failures = append(*failures, Failure{Name: "conflict sources", Got: "source ids are identical"})
	}
	if observed.FirstAlt.Evidence.ContentDigest != observed.SecondAlt.Evidence.ContentDigest {
		*failures = append(*failures, Failure{
			Name: "conflict digest",
			Got:  fmt.Sprintf("%s != %s", observed.FirstAlt.Evidence.ContentDigest, observed.SecondAlt.Evidence.ContentDigest),
		})
	}
}

func checkCacheHit(observed Observed, failures *[]Failure) {
	if !observed.CacheHit.CacheHit {
		*failures = append(*failures, Failure{Name: "cache hit", Got: "second identical query was not served from cache"})
	}
	if observed.CacheHit.SourceID != observed.First.SourceID {
		*failures = append(*failures, Failure{
			Name: "cache source retention",
			Got:  fmt.Sprintf("hit source %s != original %s", observed.CacheHit.SourceID, observed.First.SourceID),
		})
	}
	if observed.CacheHit.Evidence.CachePath == "" || observed.CacheHit.Evidence.CachePath != observed.First.Evidence.CachePath {
		*failures = append(*failures, Failure{Name: "cache path", Got: "hit lost the original cache path"})
	}
}

func checkDegraded(observed Observed, failures *[]Failure) {
	if !observed.Degraded.Degraded {
		*failures = append(*failures, Failure{Name: "degraded flag", Got: "fallback result not marked degraded"})
	}
	if observed.Degraded.Evidence.ToolVersion == "" {
		*failures = append(*failures, Failure{Name: "degraded version", Got: "actual fallback version missing"})
	}
	if observed.Degraded.Evidence.OriginalVersion == "" {
		*failures = append(*failures, Failure{Name: "original version", Got: "fallback result lacks the original tool version"})
	}
	if observed.Degraded.SourceID != "source-fallback" {
		*failures = append(*failures, Failure{Name: "fallback source", Got: observed.Degraded.SourceID})
	}
}
