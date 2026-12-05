// Package migrate implements the pre-expansion shard migration simulation:
// reproducible batch planning/execution, single-version routing, partial
// failure isolation, retained old-value rollback points, latency simulation
// and snapshot-bound query results.
package migrate

import (
	"fmt"
	"net/http"
	"time"

	"vectormigrate/internal/index"
	"vectormigrate/internal/mockdata"
	"vectormigrate/internal/vector"
)

// Canonical mock snapshot ids (see mock/vectors.json generator).
const (
	OldSnapshotID = "snap-old-d8"
	NewSnapshotID = "snap-new-d32"
)

// Capacity constants for the simulated expansion.
const (
	OldShardCapacity = 20   // 6 shards * 20 = 120 slots; old snapshot has 108 vectors (90%)
	NewShardCapacity = 4096 // 6 shards * 4096 = 24576 slots
)

// Artifact file names delivered to the JSON data directory.
const (
	ArtifactComparison     = "index-comparison.json"
	ArtifactPlan           = "migration-plan.json"
	ArtifactBatches        = "migration-batches.json"
	ArtifactShardStates    = "shard-states.json"
	ArtifactRollbackPoints = "rollback-points.json"
	ArtifactQueryResults   = "query-results.json"
	ArtifactLatency        = "query-latency.json"
	ArtifactReport         = "migration-report.json"
	ArtifactCheckReport    = "check-report.json"
)

// Lifecycle phases.
const (
	PhasePreExpansion  = "pre_expansion"
	PhaseMigrating     = "migrating"
	PhasePartialFailed = "partial_failed"
	PhaseReadyCutover  = "ready_for_cutover"
	PhaseCutoverWindow = "cutover_window"
	PhaseRolledBack    = "rolled_back"
)

// Batch/shard/window statuses.
const (
	StatusPlanned   = "planned"
	StatusRunning   = "running"
	StatusSucceeded = "succeeded"
	StatusFailed    = "failed"
	StatusServing   = "serving"
	StatusMigrating = "migrating"
	StatusMigrated  = "migrated"
	StatusRestored  = "restored"
	StatusRetained  = "retained"
	StatusActive    = "active"
	StatusUsed      = "used"
	StatusOpen      = "open"
	StatusExpired   = "expired"
)

// Fault is a typed, HTTP-mappable domain error.
type Fault struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Status  int    `json:"-"`
}

func (f *Fault) Error() string { return f.Code + ": " + f.Message }

func fault(code string, status int, format string, args ...any) *Fault {
	return &Fault{Code: code, Status: status, Message: fmt.Sprintf(format, args...)}
}

// PlanRequest configures a migration plan.
type PlanRequest struct {
	RunID         string   `json:"runId,omitempty"`
	BatchSize     int      `json:"batchSize,omitempty"`
	FailShards    []string `json:"failShards,omitempty"`
	WindowSeconds int      `json:"windowSeconds,omitempty"`
	Seed          int64    `json:"seed,omitempty"`
}

// QueryRequest addresses one query vector. Either QueryID (mock spec) or
// Values is required. Seed drives deterministic latency jitter.
type QueryRequest struct {
	QueryID     string    `json:"queryId,omitempty"`
	Dim         int       `json:"dim,omitempty"`
	Values      []float64 `json:"values,omitempty"`
	TopK        int       `json:"topK,omitempty"`
	Repetitions int       `json:"repetitions,omitempty"`
	Seed        int64     `json:"seed,omitempty"`
	PhaseHint   string    `json:"phaseHint,omitempty"`
}

// WorkloadRequest runs the mock query workload (or an explicit list).
type WorkloadRequest struct {
	Queries     []QueryRequest `json:"queries,omitempty"`
	Repetitions int            `json:"repetitions,omitempty"`
	Seed        int64          `json:"seed,omitempty"`
}

// LifecycleConfig drives the scripted end-to-end simulation.
type LifecycleConfig struct {
	Seed          int64    `json:"seed,omitempty"`
	BatchSize     int      `json:"batchSize,omitempty"`
	FailShards    []string `json:"failShards,omitempty"`
	WindowSeconds int      `json:"windowSeconds,omitempty"`
	Repetitions   int      `json:"repetitions,omitempty"`
}

// ShardOldValue is the immutable old-index value retained for rollback.
type ShardOldValue struct {
	IndexName      string                   `json:"indexName"`
	IndexVersion   index.Version            `json:"indexVersion"`
	State          string                   `json:"state"`
	Dim            int                      `json:"dim"`
	ShardCapacity  int                      `json:"shardCapacity"`
	TotalCapacity  int                      `json:"totalCapacity"`
	VectorCount    int                      `json:"vectorCount"`
	Route          string                   `json:"route"`
	SourceSnapshot mockdata.SnapshotBinding `json:"sourceSnapshot"`
	CapturedAt     time.Time                `json:"capturedAt"`
}

// ShardState is the current shard migration state plus its retained old value.
type ShardState struct {
	ShardID         string        `json:"shardId"`
	State           string        `json:"state"`
	ActiveVersion   index.Version `json:"activeVersion"`
	MigratedVersion index.Version `json:"migratedVersion,omitempty"`
	Attempts        int           `json:"attempts"`
	VectorsMigrated int           `json:"vectorsMigrated"`
	LastErrorCode   string        `json:"lastErrorCode,omitempty"`
	LastError       string        `json:"lastError,omitempty"`
	UpdatedAt       time.Time     `json:"updatedAt"`
	BatchID         string        `json:"batchId,omitempty"`
	RollbackPointID string        `json:"rollbackPointId"`
	Old             ShardOldValue `json:"old"`
}

// ShardStatesArtifact is the shard-states.json document.
type ShardStatesArtifact struct {
	RunID         string        `json:"runId"`
	GeneratedAt   time.Time     `json:"generatedAt"`
	Phase         string        `json:"phase"`
	ActiveVersion index.Version `json:"activeVersion"`
	Shards        []*ShardState `json:"shards"`
}

// RollbackPoint captures the old serving values of one shard.
type RollbackPoint struct {
	ID                string                   `json:"id"`
	RunID             string                   `json:"runId"`
	ShardID           string                   `json:"shardId"`
	Status            string                   `json:"status"`
	CreatedAt         time.Time                `json:"createdAt"`
	Old               ShardOldValue            `json:"old"`
	CandidateVersion  index.Version            `json:"candidateVersion"`
	CandidateSnapshot mockdata.SnapshotBinding `json:"candidateSnapshot"`
}

// RollbackWindow is the time-bounded rollback opportunity after cutover.
type RollbackWindow struct {
	RunID         string     `json:"runId"`
	Status        string     `json:"status"`
	WindowSeconds int        `json:"windowSeconds"`
	OpenedAt      *time.Time `json:"openedAt,omitempty"`
	Deadline      *time.Time `json:"deadline,omitempty"`
	RolledBackAt  *time.Time `json:"rolledBackAt,omitempty"`
	Reason        string     `json:"reason,omitempty"`
}

// RollbackPointsArtifact is the rollback-points.json document.
type RollbackPointsArtifact struct {
	RunID          string           `json:"runId"`
	GeneratedAt    time.Time        `json:"generatedAt"`
	RollbackWindow RollbackWindow   `json:"rollbackWindow"`
	Points         []*RollbackPoint `json:"points"`
}

// ShardMigrationResult is the per-shard outcome inside a batch attempt.
type ShardMigrationResult struct {
	ShardID            string    `json:"shardId"`
	OK                 bool      `json:"ok"`
	VectorsRead        int       `json:"vectorsRead"`
	Dim                int       `json:"dim"`
	Checksum           string    `json:"checksum"`
	SimulatedLatencyMS float64   `json:"simulatedLatencyMs"`
	Attempt            int       `json:"attempt"`
	ErrorCode          string    `json:"errorCode,omitempty"`
	Error              string    `json:"error,omitempty"`
	At                 time.Time `json:"at"`
}

// BatchAttempt records one execution pass over a batch.
type BatchAttempt struct {
	Attempt      int       `json:"attempt"`
	StartedAt    time.Time `json:"startedAt"`
	DurationMS   float64   `json:"durationMs"`
	OK           bool      `json:"ok"`
	FailedShards []string  `json:"failedShards,omitempty"`
}

// Batch is one reproducible migration unit.
type Batch struct {
	ID                  string                   `json:"id"`
	Seq                 int                      `json:"seq"`
	RunID               string                   `json:"runId"`
	BatchSize           int                      `json:"batchSize"`
	ShardIDs            []string                 `json:"shardIds"`
	TargetVersion       index.Version            `json:"targetVersion"`
	SourceSnapshot      mockdata.SnapshotBinding `json:"sourceSnapshot"`
	PlannedVectors      int                      `json:"plannedVectors"`
	Checksum            string                   `json:"checksum"`
	Status              string                   `json:"status"`
	Attempts            int                      `json:"attempts"`
	AttemptLog          []BatchAttempt           `json:"attemptLog,omitempty"`
	StartedAt           *time.Time               `json:"startedAt,omitempty"`
	FinishedAt          *time.Time               `json:"finishedAt,omitempty"`
	SimulatedDurationMS float64                  `json:"simulatedDurationMs"`
	Results             []*ShardMigrationResult  `json:"results"`
}

// Plan is the migration-plan.json document.
type Plan struct {
	RunID         string                   `json:"runId"`
	CreatedAt     time.Time                `json:"createdAt"`
	Seed          int64                    `json:"seed"`
	BatchSize     int                      `json:"batchSize"`
	WindowSeconds int                      `json:"windowSeconds"`
	FailShards    []string                 `json:"failShards"`
	OldSnapshot   mockdata.SnapshotBinding `json:"oldSnapshot"`
	NewSnapshot   mockdata.SnapshotBinding `json:"newSnapshot"`
	ShardCount    int                      `json:"shardCount"`
	BatchCount    int                      `json:"batchCount"`
	Batches       []*Batch                 `json:"batches"`
}

// BatchCounts summarizes migration progress.
type BatchCounts struct {
	BatchesTotal     int `json:"batchesTotal"`
	BatchesSucceeded int `json:"batchesSucceeded"`
	BatchesFailed    int `json:"batchesFailed"`
	ShardsTotal      int `json:"shardsTotal"`
	ShardsMigrated   int `json:"shardsMigrated"`
	ShardsFailed     int `json:"shardsFailed"`
}

// BatchesArtifact is the migration-batches.json document.
type BatchesArtifact struct {
	RunID       string      `json:"runId"`
	GeneratedAt time.Time   `json:"generatedAt"`
	Status      string      `json:"status"`
	Counts      BatchCounts `json:"counts"`
	Batches     []*Batch    `json:"batches"`
}

// RunResult is returned by Run/Retry.
type RunResult struct {
	RunID   string      `json:"runId"`
	Status  string      `json:"status"`
	Counts  BatchCounts `json:"counts"`
	Batches []*Batch    `json:"batches"`
	Plan    *Plan       `json:"plan"`
}

// ShardCapacityView is one shard row in the index comparison.
type ShardCapacityView struct {
	ShardID       string        `json:"shardId"`
	Capacity      int           `json:"capacity"`
	Loaded        int           `json:"loaded"`
	SourceVectors int           `json:"sourceVectors"`
	UsedRatio     float64       `json:"usedRatio"`
	RoutedVersion index.Version `json:"routedVersion"`
	State         string        `json:"state"`
}

// IndexCapacityView compares one index generation.
type IndexCapacityView struct {
	Name              string                   `json:"name"`
	Version           index.Version            `json:"version"`
	Generation        string                   `json:"generation"`
	Dim               int                      `json:"dim"`
	ShardCount        int                      `json:"shardCount"`
	ShardCapacity     int                      `json:"shardCapacity"`
	TotalCapacity     int                      `json:"totalCapacity"`
	LoadedVectors     int                      `json:"loadedVectors"`
	SourceVectorCount int                      `json:"sourceVectorCount"`
	UsedRatio         float64                  `json:"usedRatio"`
	SourceUsedRatio   float64                  `json:"sourceUsedRatio"`
	Headroom          int                      `json:"headroom"`
	Status            string                   `json:"status"`
	SourceSnapshot    mockdata.SnapshotBinding `json:"sourceSnapshot"`
	Shards            []ShardCapacityView      `json:"shards"`
}

// CapacityDelta quantifies the expansion.
type CapacityDelta struct {
	CapacityRatio      float64 `json:"capacityRatio"`
	ShardCapacityRatio float64 `json:"shardCapacityRatio"`
	CapacityAdded      int     `json:"capacityAdded"`
	DimChanged         bool    `json:"dimChanged"`
	DimFrom            int     `json:"dimFrom"`
	DimTo              int     `json:"dimTo"`
}

// RoutingView summarizes the published route table.
type RoutingView struct {
	ActiveVersion index.Version            `json:"activeVersion"`
	ActiveIndex   string                   `json:"activeIndex"`
	Phase         string                   `json:"phase"`
	SingleVersion bool                     `json:"singleVersion"`
	Routes        map[string]index.Version `json:"routes"`
}

// IndexComparison is the index-comparison.json document.
type IndexComparison struct {
	RunID       string             `json:"runId"`
	GeneratedAt time.Time          `json:"generatedAt"`
	Scenario    string             `json:"scenario"`
	Mock        mockdata.Inventory `json:"mockInventory"`
	Old         IndexCapacityView  `json:"old"`
	New         IndexCapacityView  `json:"new"`
	Delta       CapacityDelta      `json:"capacityDelta"`
	Routing     RoutingView        `json:"routing"`
	Verdict     string             `json:"verdict"`
	Notes       []string           `json:"notes"`
}

// LatencySummary holds deterministic latency samples for one query.
type LatencySummary struct {
	SimulatedSamplesMS []float64 `json:"simulatedSamplesMs"`
	MeasuredSamplesMS  []float64 `json:"measuredSamplesMs"`
	SimulatedMedianMS  float64   `json:"simulatedMedianMs"`
	MeasuredMedianMS   float64   `json:"measuredMedianMs"`
	P50MS              float64   `json:"p50Ms"`
	P95MS              float64   `json:"p95Ms"`
	P99MS              float64   `json:"p99Ms"`
	MeanSimulatedMS    float64   `json:"meanSimulatedMs"`
	ShardFanout        int       `json:"shardFanout"`
	ScannedVectors     int       `json:"scannedVectors"`
	Repetitions        int       `json:"repetitions"`
	Seed               int64     `json:"seed"`
}

// QueryResult is one evaluated query, always bound to the active snapshot.
type QueryResult struct {
	QueryID        string                   `json:"queryId,omitempty"`
	Kind           string                   `json:"kind,omitempty"`
	RequestedDim   int                      `json:"requestedDim"`
	TopK           int                      `json:"topK"`
	Repetitions    int                      `json:"repetitions"`
	OK             bool                     `json:"ok"`
	Phase          string                   `json:"phase"`
	ActiveVersion  index.Version            `json:"activeVersion"`
	ActiveIndex    string                   `json:"activeIndex"`
	Matches        []vector.Match           `json:"matches,omitempty"`
	Latency        LatencySummary           `json:"latency"`
	SourceSnapshot mockdata.SnapshotBinding `json:"sourceSnapshot"`
	SnapshotBound  bool                     `json:"snapshotBound"`
	ErrorCode      string                   `json:"errorCode,omitempty"`
	Error          string                   `json:"error,omitempty"`
	At             time.Time                `json:"at"`
}

// LatencyStats is a percentile summary over observations.
type LatencyStats struct {
	Count int     `json:"count"`
	Mean  float64 `json:"meanMs"`
	P50   float64 `json:"p50Ms"`
	P95   float64 `json:"p95Ms"`
	P99   float64 `json:"p99Ms"`
	Min   float64 `json:"minMs"`
	Max   float64 `json:"maxMs"`
}

// LatencyGroup aggregates queries running in one phase/version.
type LatencyGroup struct {
	Phase         string        `json:"phase"`
	ActiveVersion index.Version `json:"activeVersion"`
	QueryCount    int           `json:"queryCount"`
	Observations  int           `json:"observations"`
	Simulated     LatencyStats  `json:"simulated"`
	Measured      LatencyStats  `json:"measured"`
}

// LatencyReport is the query-latency.json document.
type LatencyReport struct {
	RunID       string         `json:"runId"`
	GeneratedAt time.Time      `json:"generatedAt"`
	Seed        int64          `json:"seed"`
	Repetitions int            `json:"repetitions"`
	Groups      []LatencyGroup `json:"groups"`
	Results     []QueryResult  `json:"results"`
	Rejected    []QueryResult  `json:"rejected"`
}

// QueryArtifact is the query-results.json document.
type QueryArtifact struct {
	RunID       string        `json:"runId"`
	GeneratedAt time.Time     `json:"generatedAt"`
	Results     []QueryResult `json:"results"`
	Rejected    []QueryResult `json:"rejected"`
}

// Check is one self-audit invariant in the scenario report.
type Check struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
}

// Event is a timeline entry.
type Event struct {
	Seq     int       `json:"seq"`
	At      time.Time `json:"at"`
	Kind    string    `json:"kind"`
	Message string    `json:"message"`
}

// ArtifactFile records a delivered file and its checksum.
type ArtifactFile struct {
	Name   string `json:"name"`
	Bytes  int64  `json:"bytes"`
	SHA256 string `json:"sha256"`
}

// ScenarioReport is the migration-report.json document and lifecycle output.
type ScenarioReport struct {
	UID                string         `json:"uid"`
	Scenario           string         `json:"scenario"`
	RunID              string         `json:"runId"`
	Seed               int64          `json:"seed"`
	ClockMode          string         `json:"clockMode"`
	StartedAt          time.Time      `json:"startedAt"`
	FinishedAt         time.Time      `json:"finishedAt"`
	FinalPhase         string         `json:"finalPhase"`
	FinalActiveVersion index.Version  `json:"finalActiveVersion"`
	Counts             BatchCounts    `json:"counts"`
	Checks             []Check        `json:"checks"`
	Events             []Event        `json:"events"`
	Artifacts          []ArtifactFile `json:"artifacts"`
	OK                 bool           `json:"ok"`
}

// StateView is the GET /api/migration/state response.
type StateView struct {
	RunID          string           `json:"runId"`
	Phase          string           `json:"phase"`
	ActiveVersion  index.Version    `json:"activeVersion"`
	Router         index.RouteTable `json:"router"`
	Counts         BatchCounts      `json:"counts"`
	Shards         []*ShardState    `json:"shards"`
	RollbackWindow RollbackWindow   `json:"rollbackWindow"`
	RollbackPoints []*RollbackPoint `json:"rollbackPoints"`
}

// HTTPStatus maps a query result error code to an HTTP status.
func ResultHTTPStatus(res *QueryResult) int {
	if res.OK {
		return http.StatusOK
	}
	switch res.ErrorCode {
	case "dimension_mismatch":
		return http.StatusBadRequest
	case "invalid_request":
		return http.StatusBadRequest
	default:
		return http.StatusUnprocessableEntity
	}
}
