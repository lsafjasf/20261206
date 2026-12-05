package migrate

import (
	"fmt"
	"sort"
	"time"

	"vectormigrate/internal/hashx"
	"vectormigrate/internal/index"
	"vectormigrate/internal/mockdata"
)

// shardChecksumPayload is the deterministic hashed content of one shard.
type shardChecksumPayload struct {
	ShardID        string   `json:"shardId"`
	SourceSnapshot string   `json:"sourceSnapshotId"`
	Dim            int      `json:"dim"`
	VectorIDs      []string `json:"vectorIds"`
	RecordsHash    string   `json:"recordsHash"`
}

// batchChecksumPayload is the deterministic hashed content of a batch.
type batchChecksumPayload struct {
	RunID         string                 `json:"runId"`
	BatchID       string                 `json:"batchId"`
	Seq           int                    `json:"seq"`
	TargetVersion string                 `json:"targetVersion"`
	Shards        []shardChecksumPayload `json:"shards"`
}

// ShardPayloadChecksum returns the stable checksum of a shard's mock records.
func ShardPayloadChecksum(ds *mockdata.Dataset, shardID string) string {
	records := ds.VectorsForShard(shardID)
	return hashx.JSONHash(records)
}

// ComputeBatchChecksum recomputes the checksum of a planned batch from the
// mock dataset. It is used by the verifier to prove batch data was not
// altered after planning.
func ComputeBatchChecksum(runID, batchID string, seq int, ds *mockdata.Dataset, shardIDs []string, target index.Version) string {
	payload := batchChecksumPayload{
		RunID:         runID,
		BatchID:       batchID,
		Seq:           seq,
		TargetVersion: string(target),
	}
	for _, sid := range shardIDs {
		records := ds.VectorsForShard(sid)
		ids := make([]string, 0, len(records))
		for _, rec := range records {
			ids = append(ids, rec.ID)
		}
		payload.Shards = append(payload.Shards, shardChecksumPayload{
			ShardID:        sid,
			SourceSnapshot: ds.ID,
			Dim:            ds.Dim,
			VectorIDs:      ids,
			RecordsHash:    hashx.JSONHash(records),
		})
	}
	return hashx.JSONHash(payload)
}

// chunkShards splits shard ids into contiguous batches of at most size.
func chunkShards(shardIDs []string, size int) [][]string {
	if size <= 0 {
		size = len(shardIDs)
	}
	var chunks [][]string
	for start := 0; start < len(shardIDs); start += size {
		end := start + size
		if end > len(shardIDs) {
			end = len(shardIDs)
		}
		chunk := append([]string(nil), shardIDs[start:end]...)
		chunks = append(chunks, chunk)
	}
	return chunks
}

// BuildPlan creates the reproducible migration plan.
func BuildPlan(runID string, now time.Time, seed int64, batchSize, windowSeconds int, failShards []string,
	oldBinding, newBinding mockdata.SnapshotBinding, newDS *mockdata.Dataset) (*Plan, error) {
	shardIDs := mockdata.ShardIDs(newDS.ShardCount)
	if batchSize > len(shardIDs) {
		batchSize = len(shardIDs)
	}
	if batchSize <= 0 {
		return nil, fault("invalid_request", 400, "batchSize must be positive")
	}
	failSet := map[string]bool{}
	for _, sid := range failShards {
		if !contains(shardIDs, sid) {
			return nil, fault("invalid_request", 400, "failShard %q is not part of the migration shard set", sid)
		}
		failSet[sid] = true
	}
	sortedFails := append([]string(nil), failShards...)
	sort.Strings(sortedFails)

	plan := &Plan{
		RunID:         runID,
		CreatedAt:     now,
		Seed:          seed,
		BatchSize:     batchSize,
		WindowSeconds: windowSeconds,
		FailShards:    sortedFails,
		OldSnapshot:   oldBinding,
		NewSnapshot:   newBinding,
		ShardCount:    len(shardIDs),
	}
	for i, chunk := range chunkShards(shardIDs, batchSize) {
		batchID := fmt.Sprintf("batch-%d", i+1)
		plannedVectors := 0
		for _, sid := range chunk {
			plannedVectors += len(newDS.VectorsForShard(sid))
		}
		batch := &Batch{
			ID:             batchID,
			Seq:            i + 1,
			RunID:          runID,
			BatchSize:      batchSize,
			ShardIDs:       append([]string(nil), chunk...),
			TargetVersion:  index.V2,
			SourceSnapshot: newBinding,
			PlannedVectors: plannedVectors,
			Checksum:       ComputeBatchChecksum(runID, batchID, i+1, newDS, chunk, index.V2),
			Status:         StatusPlanned,
			Results:        []*ShardMigrationResult{},
		}
		plan.Batches = append(plan.Batches, batch)
	}
	plan.BatchCount = len(plan.Batches)
	return plan, nil
}

func contains(items []string, want string) bool {
	for _, item := range items {
		if item == want {
			return true
		}
	}
	return false
}

// CountBatches derives aggregate counts from batches and shard states.
func CountBatches(batches []*Batch, shards map[string]*ShardState) BatchCounts {
	c := BatchCounts{BatchesTotal: len(batches), ShardsTotal: len(shards)}
	for _, b := range batches {
		switch b.Status {
		case StatusSucceeded:
			c.BatchesSucceeded++
		case StatusFailed:
			c.BatchesFailed++
		}
	}
	for _, st := range shards {
		switch st.State {
		case StatusMigrated, StatusServing, StatusRestored:
			if st.ActiveVersion == index.V2 || st.MigratedVersion == index.V2 {
				c.ShardsMigrated++
			}
		case StatusFailed:
			c.ShardsFailed++
		}
	}
	return c
}
