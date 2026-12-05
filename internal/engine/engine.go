package engine

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
	"sync"
	"time"

	"regionpolicy/internal/archive"
	"regionpolicy/internal/domain"
	"regionpolicy/internal/retrieve"
)

type QueryRequest = retrieve.Request

type AddVersionResult struct {
	Version                domain.Version    `json:"version"`
	SupersededVersionID    string            `json:"supersededVersionId,omitempty"`
	Conflicts              []domain.Conflict `json:"conflicts"`
	InvalidatedSnapshotIDs []string          `json:"invalidatedSnapshotIds"`
	Warnings               []string          `json:"warnings"`
}

type ResolveConflictRequest struct {
	Resolution string `json:"resolution"`
}

type PolicyService interface {
	ListPolicies() []domain.Policy
	GetPolicy(policyID string) (*domain.Policy, error)
	Scopes(policyID, date, region string) ([]domain.ScopeView, error)
	Query(request QueryRequest) (*domain.Snapshot, error)
	Compare(request QueryRequest) (*domain.Snapshot, error)
	SearchEvidence(request QueryRequest) ([]domain.Evidence, error)
	ListSnapshots() ([]domain.SnapshotMeta, error)
	GetSnapshot(id string) (*domain.Snapshot, error)
	ListConflicts() []domain.Conflict
	GetConflict(id string) (*domain.Conflict, error)
	ResolveConflict(id, resolution string) (*domain.Conflict, error)
	AddVersion(policyID string, version domain.Version) (*AddVersionResult, error)
}

type Engine struct {
	mu        sync.RWMutex
	policy    *domain.Policy
	store     *archive.Store
	conflicts []domain.Conflict
	now       func() time.Time
}

type Option func(*Engine)

func WithClock(now func() time.Time) Option {
	return func(engine *Engine) { engine.now = now }
}

func New(policy *domain.Policy, store *archive.Store, options ...Option) *Engine {
	engine := &Engine{policy: policy, store: store, now: time.Now}
	for _, option := range options {
		option(engine)
	}
	engine.refreshConflictsLocked(nil)
	return engine
}

var _ PolicyService = (*Engine)(nil)

func (e *Engine) Clock() time.Time {
	if e.now == nil {
		return time.Now()
	}
	return e.now()
}

func newSnapshotID(now time.Time) string {
	randomBytes := make([]byte, 3)
	_, _ = rand.Read(randomBytes)
	return fmt.Sprintf("snap-%s-%s", now.UTC().Format("20060102T150405.000Z"), hex.EncodeToString(randomBytes))
}

func clonePolicy(policy *domain.Policy) domain.Policy {
	if policy == nil {
		return domain.Policy{}
	}
	clone := *policy
	clone.Regions = append([]domain.Region(nil), policy.Regions...)
	clone.Versions = make([]domain.Version, len(policy.Versions))
	for i := range policy.Versions {
		version := policy.Versions[i]
		version.Clauses = append([]domain.Clause(nil), policy.Versions[i].Clauses...)
		for j := range version.Clauses {
			if policy.Versions[i].Clauses[j].Metric != nil {
				metric := *policy.Versions[i].Clauses[j].Metric
				version.Clauses[j].Metric = &metric
			}
			version.Clauses[j].Tags = append([]string(nil), policy.Versions[i].Clauses[j].Tags...)
		}
		clone.Versions[i] = version
	}
	return clone
}

func (e *Engine) ListPolicies() []domain.Policy {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return []domain.Policy{clonePolicy(e.policy)}
}

func (e *Engine) GetPolicy(policyID string) (*domain.Policy, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	if policyID != "" && policyID != e.policy.ID {
		return nil, domain.NewNotFoundError("制度", policyID)
	}
	policy := clonePolicy(e.policy)
	return &policy, nil
}

func (e *Engine) Scopes(policyID, date, region string) ([]domain.ScopeView, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	if policyID != "" && policyID != e.policy.ID {
		return nil, domain.NewNotFoundError("制度", policyID)
	}
	if date == "" {
		date = e.Clock().Format(domain.DateLayout)
	}
	views, err := retrieve.ResolveScopes(e.policy, date)
	if err != nil {
		return nil, err
	}
	views = retrieve.AttachConflictIDs(views, e.conflicts)
	if region != "" {
		filtered := make([]domain.ScopeView, 0)
		for _, view := range views {
			if view.Region == region || view.Region == normalizeCode(region) {
				filtered = append(filtered, view)
			}
		}
		views = filtered
	}
	return views, nil
}

func normalizeCode(value string) string {
	return strings.ToUpper(strings.TrimSpace(value))
}
