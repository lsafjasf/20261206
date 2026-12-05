package migrate

import (
	"errors"
	"fmt"
	"sync"
	"time"

	"vectormigrate/internal/index"
	"vectormigrate/internal/mockdata"
	"vectormigrate/internal/store"
)

// Config configures an Orchestrator.
type Config struct {
	MockPath      string
	DataDir       string
	Seed          int64
	BatchSize     int
	WindowSeconds int
	Clock         *Clock
}

// runState is the mutable state of the current migration run.
type runState struct {
	RunID         string
	Seed          int64
	BatchSize     int
	WindowSeconds int
	FailSet       map[string]bool
	FailConsumed  map[string]bool
	Plan          *Plan
	Shards        map[string]*ShardState
	Points        []*RollbackPoint
	Window        RollbackWindow
	Events        []Event
	EventSeq      int
}

// Orchestrator owns indexes, the router and the migration lifecycle. It is
// safe for concurrent HTTP use; all state transitions hold mu.
type Orchestrator struct {
	cfg      Config
	store    *store.Store
	clock    *Clock
	mock     *mockdata.MockFile
	manifest mockdata.FileManifest
	oldDS    *mockdata.Dataset
	newDS    *mockdata.Dataset
	oldBind  mockdata.SnapshotBinding
	newBind  mockdata.SnapshotBinding
	oldIdx   *index.Index
	newIdx   *index.Index
	router   *index.Router

	mu  sync.Mutex
	run *runState
}

// New loads the mock, builds both indexes and the initial v1 route table and
// writes the baseline comparison/shard/rollback artifacts.
func New(cfg Config) (*Orchestrator, error) {
	if cfg.MockPath == "" {
		return nil, errors.New("migrate: mock path is required")
	}
	if cfg.DataDir == "" {
		return nil, errors.New("migrate: data directory is required")
	}
	st, err := store.New(cfg.DataDir)
	if err != nil {
		return nil, err
	}
	mf, _, manifest, err := mockdata.Load(cfg.MockPath)
	if err != nil {
		return nil, err
	}
	o := &Orchestrator{
		cfg:      cfg,
		store:    st,
		clock:    cfg.Clock,
		mock:     mf,
		manifest: manifest,
	}
	if o.clock == nil {
		o.clock = NewWallClock()
	}
	if o.cfg.Seed == 0 {
		o.cfg.Seed = manifest.Seed
	}
	if o.cfg.BatchSize <= 0 {
		o.cfg.BatchSize = 2
	}
	if o.cfg.WindowSeconds <= 0 {
		o.cfg.WindowSeconds = 1800
	}
	if err := o.resolveSnapshots(); err != nil {
		return nil, err
	}
	o.resetLocked()
	if err := o.persistBaselineLocked(); err != nil {
		return nil, err
	}
	return o, nil
}

// DataDir exposes the artifact directory (for static artifact serving).
func (o *Orchestrator) DataDir() string { return o.store.Dir() }

// MockPath returns the configured mock path.
func (o *Orchestrator) MockPath() string { return o.cfg.MockPath }

// ListArtifacts lists delivered JSON files with sizes and checksums.
func (o *Orchestrator) ListArtifacts() ([]store.FileInfo, error) {
	return o.store.ListJSON()
}

// Manifest returns the loaded mock file manifest.
func (o *Orchestrator) Manifest() mockdata.FileManifest { return o.manifest }

// Mock returns the loaded mock document.
func (o *Orchestrator) Mock() *mockdata.MockFile { return o.mock }

func (o *Orchestrator) resolveSnapshots() error {
	for i := range o.mock.Datasets {
		ds := &o.mock.Datasets[i]
		switch ds.Role {
		case "old_baseline":
			o.oldDS = ds
		case "new_expansion":
			o.newDS = ds
		}
	}
	if o.oldDS == nil {
		return fmt.Errorf("mock missing old_baseline dataset (%s)", OldSnapshotID)
	}
	if o.newDS == nil {
		return fmt.Errorf("mock missing new_expansion dataset (%s)", NewSnapshotID)
	}
	for _, b := range o.manifest.Datasets {
		switch b.ID {
		case o.oldDS.ID:
			o.oldBind = b
		case o.newDS.ID:
			o.newBind = b
		}
	}
	if o.oldBind.ID == "" || o.newBind.ID == "" {
		return errors.New("mock manifest missing snapshot bindings")
	}
	return nil
}

// resetLocked rebuilds indexes and the v1 router and clears run state.
// Caller must hold o.mu.
func (o *Orchestrator) resetLocked() {
	now := o.clock.Now()
	o.oldIdx = index.NewIndex(index.OldName, index.V1, "legacy-capacity", o.oldDS, o.oldBind, OldShardCapacity, true, now)
	o.newIdx = index.NewIndex(index.NewName, index.V2, "expanded-capacity", o.newDS, o.newBind, NewShardCapacity, false, now)
	routes := index.RouteAll(o.oldIdx.ShardIDs(), index.V1)
	o.router = index.NewRouter(index.RouteTable{
		ActiveVersion: index.V1,
		ActiveIndex:   index.OldName,
		Phase:         PhasePreExpansion,
		Routes:        routes,
		UpdatedAt:     now,
	})
	o.run = &runState{
		Shards:       map[string]*ShardState{},
		FailSet:      map[string]bool{},
		FailConsumed: map[string]bool{},
		Window:       RollbackWindow{Status: StatusPlanned, WindowSeconds: o.cfg.WindowSeconds},
	}
	for _, sid := range o.oldIdx.ShardIDs() {
		o.run.Shards[sid] = &ShardState{
			ShardID:       sid,
			State:         StatusServing,
			ActiveVersion: index.V1,
			UpdatedAt:     now,
			Old:           o.captureOldValueLocked(sid, now),
		}
	}
}

// Reset restores the baseline pre-migration state and rewrites artifacts.
func (o *Orchestrator) Reset() error {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.resetLocked()
	return o.persistBaselineLocked()
}

func (o *Orchestrator) captureOldValueLocked(sid string, now time.Time) ShardOldValue {
	sh, _ := o.oldIdx.Shard(sid)
	count := 0
	if sh != nil {
		count = len(sh.Records)
	}
	return ShardOldValue{
		IndexName:      o.oldIdx.Name,
		IndexVersion:   o.oldIdx.Version,
		State:          StatusServing,
		Dim:            o.oldIdx.Dim,
		ShardCapacity:  o.oldIdx.ShardCapacity,
		TotalCapacity:  o.oldIdx.TotalCapacity(),
		VectorCount:    count,
		Route:          "old-index:" + o.oldIdx.Name,
		SourceSnapshot: o.oldBind,
		CapturedAt:     now,
	}
}

func (o *Orchestrator) currentRunIDLocked() string {
	if o.run != nil && o.run.RunID != "" {
		return o.run.RunID
	}
	return "baseline"
}

func (o *Orchestrator) shardSliceLocked() []*ShardState {
	ids := o.oldIdx.ShardIDs()
	out := make([]*ShardState, 0, len(ids))
	for _, sid := range ids {
		if st, ok := o.run.Shards[sid]; ok {
			out = append(out, st)
		}
	}
	return out
}

func (o *Orchestrator) batchesLocked() []*Batch {
	if o.run.Plan == nil {
		return nil
	}
	return o.run.Plan.Batches
}

func (o *Orchestrator) countsLocked() BatchCounts {
	return CountBatches(o.batchesLocked(), o.run.Shards)
}

func (o *Orchestrator) overallBatchStatusLocked() string {
	batches := o.batchesLocked()
	if len(batches) == 0 {
		return StatusPlanned
	}
	hasFailed, hasRunning, allSucceeded := false, false, true
	for _, b := range batches {
		switch b.Status {
		case StatusFailed:
			hasFailed = true
			allSucceeded = false
		case StatusRunning:
			hasRunning = true
			allSucceeded = false
		case StatusPlanned:
			allSucceeded = false
		default:
			if b.Status != StatusSucceeded {
				allSucceeded = false
			}
		}
	}
	switch {
	case hasFailed:
		return StatusFailed
	case hasRunning:
		return StatusRunning
	case allSucceeded:
		return StatusSucceeded
	default:
		return StatusPlanned
	}
}

func (o *Orchestrator) persistBaselineLocked() error {
	if err := o.writeComparisonLocked(); err != nil {
		return err
	}
	return o.writeShardsLocked()
}

func (o *Orchestrator) writeComparisonLocked() error {
	return o.store.Write(ArtifactComparison, o.buildComparisonLocked("baseline"))
}

func (o *Orchestrator) writeShardsLocked() error {
	rt := o.router.Current()
	art := ShardStatesArtifact{
		RunID:         o.currentRunIDLocked(),
		GeneratedAt:   o.clock.Now(),
		Phase:         rt.Phase,
		ActiveVersion: rt.ActiveVersion,
		Shards:        o.shardSliceLocked(),
	}
	return o.store.Write(ArtifactShardStates, art)
}

func (o *Orchestrator) writePointsLocked() error {
	points := o.run.Points
	if points == nil {
		points = []*RollbackPoint{}
	}
	art := RollbackPointsArtifact{
		RunID:          o.currentRunIDLocked(),
		GeneratedAt:    o.clock.Now(),
		RollbackWindow: o.run.Window,
		Points:         points,
	}
	return o.store.Write(ArtifactRollbackPoints, art)
}

func (o *Orchestrator) writePlanLocked() error {
	return o.store.Write(ArtifactPlan, o.run.Plan)
}

func (o *Orchestrator) writeBatchesLocked() error {
	art := BatchesArtifact{
		RunID:       o.currentRunIDLocked(),
		GeneratedAt: o.clock.Now(),
		Status:      o.overallBatchStatusLocked(),
		Counts:      o.countsLocked(),
		Batches:     o.batchesLocked(),
	}
	return o.store.Write(ArtifactBatches, art)
}

// PersistComparison rewrites index-comparison.json from current state.
func (o *Orchestrator) PersistComparison() error {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.writeComparisonLocked()
}

// Comparison returns the current old/new capacity and routing comparison.
func (o *Orchestrator) Comparison() *IndexComparison {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.buildComparisonLocked("live")
}

// StateView is defined together with the lifecycle operations in execution.go.

// ReloadMock re-reads the mock fixture and refreshes the inventory manifest.
// Index snapshot bindings remain pinned to the snapshot they were built from.
func (o *Orchestrator) ReloadMock() (*mockdata.FileManifest, mockdata.Inventory, error) {
	mf, _, manifest, err := mockdata.Load(o.cfg.MockPath)
	if err != nil {
		return nil, mockdata.Inventory{}, err
	}
	o.mu.Lock()
	o.mock = mf
	o.manifest = manifest
	o.mu.Unlock()
	inv := manifest.Inventory(mf)
	return &manifest, inv, nil
}

func (o *Orchestrator) buildComparisonLocked(scenario string) *IndexComparison {
	rt := o.router.Current()
	counts := o.countsLocked()
	oldStatus := StatusServing
	newStatus := "provisioned"
	switch {
	case o.newIdx.VectorCount() == 0:
		newStatus = "provisioned"
	case o.newIdx.VectorCount() >= len(o.newDS.Vectors):
		newStatus = "ready"
	default:
		newStatus = "staged"
	}
	if rt.ActiveVersion == index.V2 {
		newStatus = StatusServing
		oldStatus = "standby"
	}
	cmp := &IndexComparison{
		RunID:       o.currentRunIDLocked(),
		GeneratedAt: o.clock.Now(),
		Scenario:    scenario,
		Mock:        o.manifest.Inventory(o.mock),
		Old:         o.buildIndexViewLocked(o.oldIdx, o.oldDS, o.oldBind, oldStatus, rt.Routes),
		New:         o.buildIndexViewLocked(o.newIdx, o.newDS, o.newBind, newStatus, rt.Routes),
		Routing: RoutingView{
			ActiveVersion: rt.ActiveVersion,
			ActiveIndex:   rt.ActiveIndex,
			Phase:         rt.Phase,
			SingleVersion: true,
			Routes:        rt.Routes,
		},
	}
	cmp.Delta = CapacityDelta{
		CapacityRatio:      roundMS(float64(cmp.New.TotalCapacity)/float64(cmp.Old.TotalCapacity), 2),
		ShardCapacityRatio: roundMS(float64(cmp.New.ShardCapacity)/float64(cmp.Old.ShardCapacity), 2),
		CapacityAdded:      cmp.New.TotalCapacity - cmp.Old.TotalCapacity,
		DimChanged:         cmp.Old.Dim != cmp.New.Dim,
		DimFrom:            cmp.Old.Dim,
		DimTo:              cmp.New.Dim,
	}
	cmp.Verdict = fmt.Sprintf(
		"old index %s dim=%d at %.0f%% source capacity (%d/%d slots); expansion target %s dim=%d with %d slots (%.1fx capacity)",
		cmp.Old.Name, cmp.Old.Dim, cmp.Old.SourceUsedRatio*100,
		cmp.Old.SourceVectorCount, cmp.Old.TotalCapacity,
		cmp.New.Name, cmp.New.Dim, cmp.New.TotalCapacity, cmp.Delta.CapacityRatio,
	)
	cmp.Notes = []string{
		fmt.Sprintf("local mock contains %d vectors across dimensions %v", cmp.Mock.TotalVectors, cmp.Mock.Dimensions),
		"queries are routed to exactly one active index version; the other version is never queried during migration",
		fmt.Sprintf("migration progress: %d/%d shards migrated, %d failed", counts.ShardsMigrated, counts.ShardsTotal, counts.ShardsFailed),
	}
	return cmp
}

func (o *Orchestrator) buildIndexViewLocked(idx *index.Index, ds *mockdata.Dataset, binding mockdata.SnapshotBinding, status string, routes map[string]index.Version) IndexCapacityView {
	view := IndexCapacityView{
		Name:              idx.Name,
		Version:           idx.Version,
		Generation:        idx.Generation,
		Dim:               idx.Dim,
		ShardCount:        len(idx.ShardIDs()),
		ShardCapacity:     idx.ShardCapacity,
		TotalCapacity:     idx.TotalCapacity(),
		LoadedVectors:     idx.VectorCount(),
		SourceVectorCount: len(ds.Vectors),
		SourceSnapshot:    binding,
		Status:            status,
	}
	if view.TotalCapacity > 0 {
		view.UsedRatio = roundMS(float64(view.LoadedVectors)/float64(view.TotalCapacity), 4)
		view.SourceUsedRatio = roundMS(float64(view.SourceVectorCount)/float64(view.TotalCapacity), 4)
	}
	view.Headroom = view.TotalCapacity - view.SourceVectorCount
	for _, sid := range idx.ShardIDs() {
		sh, _ := idx.Shard(sid)
		sourceCount := len(ds.VectorsForShard(sid))
		sv := ShardCapacityView{
			ShardID:       sid,
			Capacity:      idx.ShardCapacity,
			Loaded:        len(sh.Records),
			SourceVectors: sourceCount,
			RoutedVersion: routes[sid],
			State:         o.run.Shards[sid].State,
		}
		if sv.Capacity > 0 {
			sv.UsedRatio = roundMS(float64(sv.Loaded)/float64(sv.Capacity), 4)
		}
		view.Shards = append(view.Shards, sv)
	}
	return view
}
