package replan

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

// Sentinel errors mapped to HTTP statuses by the server.
var (
	ErrNotFound     = errors.New("replan: 运行或资源不存在")
	ErrBadRequest   = errors.New("replan: 请求参数不合法")
	ErrLateResult   = errors.New("replan: 迟到的旧版本结果仅作为证据留存，不触发写入")
	ErrPermission   = errors.New("replan: 当前权限不足，无法完成该处理")
	ErrLockConflict = errors.New("replan: 人工锁定项与新计划冲突，需要人工裁决")
)

// Engine coordinates plan execution and mid-run reconciliation.
type Engine struct {
	Store *Store
	Authz *PermissionStore
	GW    Gateway
	now   func() time.Time

	coordMu sync.Mutex
	coords  map[string]*runCoord
}

// runCoord is the per-run serialized execution/reconciliation state.
type runCoord struct {
	mu          sync.Mutex
	runMu       sync.Mutex
	initialized bool
	plan        Plan
	cp          Checkpoint
	recon       *Snapshot
}

// NewEngine wires the store, permission store and gateway.
func NewEngine(st *Store, az *PermissionStore, gw Gateway) *Engine {
	if az == nil {
		az = NewPermissionStore()
	}
	if gw == nil {
		gw = NewMockGateway()
	}
	return &Engine{Store: st, Authz: az, GW: gw, now: time.Now, coords: map[string]*runCoord{}}
}

func (e *Engine) clock() time.Time {
	if e.now != nil {
		return e.now()
	}
	return time.Now()
}

func (e *Engine) coord(runID string) *runCoord {
	e.coordMu.Lock()
	defer e.coordMu.Unlock()
	c, ok := e.coords[runID]
	if !ok {
		c = &runCoord{}
		e.coords[runID] = c
	}
	return c
}

// loadCoordLocked loads the effective plan and checkpoint from disk once.
// Caller must hold c.mu.
func (e *Engine) loadCoordLocked(c *runCoord, runID string) error {
	if c.initialized {
		return nil
	}
	p, ok := e.Store.LatestPlan(runID)
	if !ok {
		return fmt.Errorf("%w: %s", ErrNotFound, runID)
	}
	c.plan = p
	c.cp = e.Store.LoadCheckpoint(runID)
	if c.cp.Nodes == nil {
		c.cp.Nodes = map[string]NodeRecord{}
	}
	c.initialized = true
	return nil
}

func orDefault(v, def string) string {
	if strings.TrimSpace(v) == "" {
		return def
	}
	return v
}

func stepInPlan(p Plan, stepID string) (Step, bool) {
	for _, s := range p.Steps {
		if s.ID == stepID {
			return s, true
		}
	}
	return Step{}, false
}

// appendEventLocked appends an event to the checkpoint. Caller holds c.mu.
func (e *Engine) appendEventLocked(c *runCoord, stepID, typ, detail, version string) Event {
	ev := Event{
		Seq: len(c.cp.Events) + 1, At: e.clock(), StepID: stepID,
		Type: typ, Detail: detail, Version: version,
	}
	c.cp.Events = append(c.cp.Events, ev)
	return ev
}

func (e *Engine) saveCPLocked(c *runCoord) error {
	c.cp.UpdatedAt = e.clock()
	return e.Store.SaveCheckpoint(c.cp)
}

// CreateRunRequest creates a run with its initial plan version.
type CreateRunRequest struct {
	ID       string `json:"id"`
	GoalText string `json:"goal_text"`
	GoalID   string `json:"goal_id"`
	Operator string `json:"operator"`
	Plan     *Plan  `json:"plan"`
}

// CreateRun validates and persists the initial run and plan.
func (e *Engine) CreateRun(req CreateRunRequest) (Run, Plan, error) {
	if req.Plan == nil {
		return Run{}, Plan{}, fmt.Errorf("%w: plan 必填", ErrBadRequest)
	}
	p := *req.Plan
	runID := req.ID
	if runID == "" {
		runID = e.Store.NextID("run")
	}
	p.RunID = runID
	if p.ID == "" {
		p.ID = e.Store.NextID("plan")
	}
	if p.CreatedAt.IsZero() {
		p.CreatedAt = e.clock()
	}
	if p.Revision == 0 {
		p.Revision = 1
	}
	if p.Version == "" {
		p.Version = fmt.Sprintf("v%d.0.0", p.Revision)
	}
	if p.Goal.Text == "" {
		p.Goal.Text = req.GoalText
	}
	if strings.TrimSpace(p.Goal.Text) == "" {
		return Run{}, Plan{}, fmt.Errorf("%w: goal.text 必填", ErrBadRequest)
	}
	if p.Goal.ID == "" {
		p.Goal.ID = "goal-" + runID
	}
	if p.Goal.Revision == 0 {
		p.Goal.Revision = 1
	}
	if p.Goal.UpdatedAt.IsZero() {
		p.Goal.UpdatedAt = p.CreatedAt
	}
	if err := ValidatePlan(&p); err != nil {
		return Run{}, Plan{}, err
	}
	now := e.clock()
	run := Run{
		ID: runID, GoalID: p.Goal.ID, CurrentVersion: p.Version, CurrentPlanID: p.ID,
		State: RunCreated, CreatedAt: now, UpdatedAt: now,
	}
	if err := e.Store.PutRun(run); err != nil {
		return Run{}, Plan{}, err
	}
	if err := e.Store.PutPlan(p); err != nil {
		return Run{}, Plan{}, err
	}
	_ = e.Store.AppendAudit(AuditEntry{
		Operator: orDefault(req.Operator, "human"), Action: "create_run", RunID: runID,
		Detail: fmt.Sprintf("plan %s steps=%d goal=%q", p.Version, len(p.Steps), p.Goal.Text),
	})
	return run, p, nil
}

// AddLock adds a manual lock. The same active lock for a step is idempotent
// (repeated submissions collapse into one lock).
func (e *Engine) AddLock(runID, stepID, reason, operator string) (Lock, error) {
	if _, ok := e.Store.GetRun(runID); !ok {
		return Lock{}, fmt.Errorf("%w: %s", ErrNotFound, runID)
	}
	c := e.coord(runID)
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := e.loadCoordLocked(c, runID); err != nil {
		return Lock{}, err
	}
	if _, ok := stepInPlan(c.plan, stepID); !ok {
		return Lock{}, fmt.Errorf("%w: 步骤 %s 不在当前计划 %s 中", ErrBadRequest, stepID, c.plan.Version)
	}
	for _, l := range e.Store.LocksFor(runID) {
		if l.StepID == stepID && l.Active {
			return l, nil
		}
	}
	l := Lock{
		ID: e.Store.NextID("lock"), RunID: runID, StepID: stepID,
		Reason: orDefault(reason, "人工锁定"), LockedBy: orDefault(operator, "human"),
		Active: true, CreatedAt: e.clock(),
	}
	if err := e.Store.AddLock(l); err != nil {
		return Lock{}, err
	}
	e.appendEventLocked(c, stepID, "locked", fmt.Sprintf("人工锁定步骤：%s（%s）", stepID, l.Reason), c.plan.Version)
	if err := e.saveCPLocked(c); err != nil {
		return Lock{}, err
	}
	_ = e.Store.AppendAudit(AuditEntry{Operator: orDefault(operator, "human"), Action: "lock", RunID: runID, Detail: "step=" + stepID + " reason=" + l.Reason})
	return l, nil
}

// RemoveLock deactivates a manual lock.
func (e *Engine) RemoveLock(runID, stepID, operator string) error {
	if _, ok := e.Store.GetRun(runID); !ok {
		return fmt.Errorf("%w: %s", ErrNotFound, runID)
	}
	for _, l := range e.Store.LocksFor(runID) {
		if l.StepID == stepID && l.Active {
			l.Active = false
			now := e.clock()
			l.RemovedAt = &now
			if err := e.Store.UpdateLock(l); err != nil {
				return err
			}
			c := e.coord(runID)
			c.mu.Lock()
			if c.initialized {
				e.appendEventLocked(c, stepID, "unlocked", "人工解除锁定", c.plan.Version)
				_ = e.saveCPLocked(c)
			}
			c.mu.Unlock()
			_ = e.Store.AppendAudit(AuditEntry{Operator: orDefault(operator, "human"), Action: "unlock", RunID: runID, Detail: "step=" + stepID})
			return nil
		}
	}
	return fmt.Errorf("%w: 活动锁定 %s 不存在", ErrNotFound, stepID)
}
