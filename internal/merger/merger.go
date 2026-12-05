package merger

import (
	"fmt"
	"sync"
	"time"

	"alertmerge/internal/domain"
)

// Registry 负责把重复告警合并为复核案件，并维护可追溯状态。
type Registry struct {
	mu     sync.RWMutex
	cases  map[domain.DedupKey]*domain.ReviewCase
	caseID map[string]domain.DedupKey
	seq    int64
	now    func() time.Time
}

func New(now func() time.Time) *Registry {
	if now == nil {
		now = time.Now
	}
	return &Registry{
		cases:  make(map[domain.DedupKey]*domain.ReviewCase),
		caseID: make(map[string]domain.DedupKey),
		now:    now,
	}
}

func (r *Registry) nextID(prefix string) string {
	r.seq++
	return fmt.Sprintf("%s-%04d", prefix, r.seq)
}

// Ingest 消费一条告警：同键合并，不同任务分别登记。
// 返回案件快照、案件是否为新建、任务是否为新建。
func (r *Registry) Ingest(alert domain.Alert) (*domain.ReviewCase, bool, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()

	key := domain.DedupKey{
		RootRequest: alert.RootRequest,
		Stage:       alert.Stage,
		Idempotency: alert.Idempotency,
	}
	now := r.now()
	created := false

	reviewCase := r.cases[key]
	if reviewCase == nil {
		created = true
		reviewCase = &domain.ReviewCase{
			ID:        r.nextID("case"),
			Key:       key,
			Tasks:     make(map[string]*domain.TaskRecord),
			Evidence:  make(map[string]*domain.Evidence),
			History:   make([]*domain.ExecRecord, 0),
			CreatedAt: now,
		}
		r.cases[key] = reviewCase
		r.caseID[reviewCase.ID] = key
	}
	reviewCase.AlertCount++
	reviewCase.UpdatedAt = now

	evidence := &domain.Evidence{
		ID:          r.nextID("ev"),
		Source:      "alert:" + alert.AlertID,
		Detail:      alert.Message,
		CollectedAt: alert.OccurredAt,
	}
	reviewCase.Evidence[evidence.ID] = evidence

	taskCreated := false
	task := reviewCase.Tasks[alert.TaskID]
	if task == nil {
		taskCreated = true
		task = &domain.TaskRecord{
			ID:        alert.TaskID,
			CaseID:    reviewCase.ID,
			Resource:  alert.Resource,
			Status:    domain.TaskOpen,
			FirstSeen: now,
		}
		reviewCase.Tasks[alert.TaskID] = task
	}
	task.AlertCount++

	reviewCase.History = append(reviewCase.History, &domain.ExecRecord{
		ID:          r.nextID("rec"),
		CaseID:      reviewCase.ID,
		TaskID:      alert.TaskID,
		Action:      "alert.ingest",
		Outcome:     "merged",
		EvidenceIDs: []string{evidence.ID},
		Detail:      fmt.Sprintf("alert %s merged on key %+v", alert.AlertID, key),
		At:          now,
	})

	return cloneCase(reviewCase), created, taskCreated
}

// Get 按案件 ID 取快照。
func (r *Registry) Get(caseID string) (*domain.ReviewCase, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	key, ok := r.caseID[caseID]
	if !ok {
		return nil, false
	}
	return cloneCase(r.cases[key]), true
}

// List 返回所有案件快照，按创建顺序。
func (r *Registry) List() []*domain.ReviewCase {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]*domain.ReviewCase, 0, len(r.cases))
	for _, reviewCase := range r.cases {
		out = append(out, cloneCase(reviewCase))
	}
	sortCases(out)
	return out
}

// WithCase 在写锁内执行变更函数，返回变更后的快照。
func (r *Registry) WithCase(caseID string, fn func(*domain.ReviewCase, func(string) string) error) (*domain.ReviewCase, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	key, ok := r.caseID[caseID]
	if !ok {
		return nil, fmt.Errorf("case %q not found", caseID)
	}
	reviewCase := r.cases[key]
	if err := fn(reviewCase, func(prefix string) string { return r.nextID(prefix) }); err != nil {
		return nil, err
	}
	reviewCase.UpdatedAt = r.now()
	return cloneCase(reviewCase), nil
}

func sortCases(cases []*domain.ReviewCase) {
	for i := 1; i < len(cases); i++ {
		for j := i; j > 0 && cases[j-1].CreatedAt.After(cases[j].CreatedAt); j-- {
			cases[j-1], cases[j] = cases[j], cases[j-1]
		}
	}
}

func cloneCase(in *domain.ReviewCase) *domain.ReviewCase {
	out := *in
	out.Tasks = make(map[string]*domain.TaskRecord, len(in.Tasks))
	for k, v := range in.Tasks {
		task := *v
		out.Tasks[k] = &task
	}
	out.Evidence = make(map[string]*domain.Evidence, len(in.Evidence))
	for k, v := range in.Evidence {
		ev := *v
		out.Evidence[k] = &ev
	}
	out.History = make([]*domain.ExecRecord, len(in.History))
	for i, v := range in.History {
		rec := *v
		rec.EvidenceIDs = append([]string(nil), v.EvidenceIDs...)
		out.History[i] = &rec
	}
	return &out
}
