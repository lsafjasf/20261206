// Package scheduler 实现多智能体事件唤醒排队：兼顾租户配额、风险等级与低优先级防饥饿。
package scheduler

import (
	"errors"
	"sort"
	"strconv"
	"sync"
	"time"

	"eventwake/domain"
	"eventwake/store"
)

// ErrDuplicate 表示该通知对应的请求已存在或已处理。
var ErrDuplicate = errors.New("duplicate notification")

// Registry 用于恢复后重新校验订阅是否仍有效。
type Registry interface {
	IsSubscribed(tenantID, agentID string) bool
}

// Clock 返回当前时间，便于注入虚拟时钟做确定性演示与测试。
type Clock func() time.Time

// Config 是调度器配置。
type Config struct {
	// TenantQuota 每个配额周期内单租户允许唤醒次数。
	TenantQuota int
	// QuotaWindow 配额周期长度；零值默认为 1 分钟。
	QuotaWindow time.Duration
	// StarveAfter 低优先级请求等待超过该时长即视为饥饿，下一轮强制提升。
	StarveAfter time.Duration
	// MaxTTL 请求自入队起的最长存活时间，超过则判为过期。
	MaxTTL time.Duration
}

type tenantState struct {
	cycle     string
	used      int
	remaining int
}

type queued struct {
	req domain.WakeRequest
	seq int64
}

// Scheduler 是线程安全的唤醒调度器。
type Scheduler struct {
	mu      sync.Mutex
	cfg     Config
	now     Clock
	st      *store.Store
	log     *EvidenceLog
	queue   []queued
	tenants map[string]*tenantState
	seen    map[string]struct{}
	seq     int64
	cycle   string
}

// New 创建调度器。store 与 log 可为 nil（测试场景）。
func New(cfg Config, clock Clock, st *store.Store, log *EvidenceLog) *Scheduler {
	if clock == nil {
		clock = time.Now
	}
	if cfg.QuotaWindow <= 0 {
		cfg.QuotaWindow = time.Minute
	}
	return &Scheduler{
		cfg:     cfg,
		now:     clock,
		st:      st,
		log:     log,
		tenants: make(map[string]*tenantState),
		seen:    make(map[string]struct{}),
	}
}

func (s *Scheduler) cycleAt(now time.Time) string {
	return strconv.FormatInt(now.UnixNano()/int64(s.cfg.QuotaWindow), 10)
}

func (s *Scheduler) tenant(tid, cycle string) *tenantState {
	t, ok := s.tenants[tid]
	if !ok || t.cycle != cycle {
		t = &tenantState{cycle: cycle, remaining: s.cfg.TenantQuota}
		s.tenants[tid] = t
	}
	return t
}

func (s *Scheduler) isStarved(r domain.WakeRequest, now time.Time) bool {
	if r.Priority != domain.PriorityLow {
		return false
	}
	return now.Sub(r.EnqueuedAt) >= s.cfg.StarveAfter
}

// decision 计算某个请求在当前决策快照下的完整排序键位置。
func (s *Scheduler) less(a, b queued, now time.Time) bool {
	// 1. 饥饿的低优先级请求强制提升到队首，保证不长期饥饿。
	sa, sb := s.isStarved(a.req, now), s.isStarved(b.req, now)
	if sa != sb {
		return sa
	}
	// 2. 高优先级事件先于低优先级。
	if a.req.Priority != b.req.Priority {
		return a.req.Priority > b.req.Priority
	}
	// 3. 同优先级按风险等级降序。
	if a.req.Risk != b.req.Risk {
		return a.req.Risk > b.req.Risk
	}
	// 4. 兼顾租户配额：剩余配额更多的租户优先，避免单一租户占满。
	cycle := s.cycleAt(now)
	ra := s.tenant(a.req.TenantID, cycle).remaining
	rb := s.tenant(b.req.TenantID, cycle).remaining
	if ra != rb {
		return ra > rb
	}
	// 5. 平局按入队先后（FIFO）。
	return a.seq < b.seq
}

// EnqueueResult 是入队结果，含排队位置与去重/拒绝信息。
type EnqueueResult struct {
	Request domain.WakeRequest
	Status  domain.Status
	Reason  string
	// QueuePosition 入队时的排队位置（1 起），重复/拒绝时为 0。
	QueuePosition int
	// QueueDepth 入队后队列总深度。
	QueueDepth int
}

// Enqueue 接收一条通知并尝试入队，重复通知会被识别并归档。
func (s *Scheduler) Enqueue(n domain.Notification) (EnqueueResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	key := n.DedupKey()

	if _, ok := s.seen[key]; ok {
		s.recordProcessed(key, n, domain.StatusDuplicate)
		s.evidence(n, PhaseDuplicate, domain.StatusDuplicate, "dedup key already queued or processed", 0, len(s.queue), now, false)
		return EnqueueResult{Status: domain.StatusDuplicate, Reason: "duplicate", QueueDepth: len(s.queue)}, ErrDuplicate
	}

	s.seq++
	req := domain.WakeRequest{
		ID:         "wake-" + n.Event.ID + "-" + n.Event.AgentID,
		EventID:    n.Event.ID,
		Source:     n.Source,
		TenantID:   n.Event.TenantID,
		AgentID:    n.Event.AgentID,
		Priority:   n.Event.Priority,
		Risk:       n.Event.Risk,
		Version:    n.Event.Version,
		Status:     domain.StatusQueued,
		EnqueuedAt: now,
		ExpiresAt:  now.Add(s.cfg.MaxTTL),
	}
	s.seen[key] = struct{}{}
	s.queue = append(s.queue, queued{req: req, seq: s.seq})

	// 入队位置按当前决策排序确定，给出可复现的排队位置证据。
	idx := s.sortedIndexLocked(req.ID, now)
	s.persistPendingLocked()
	s.evidence(n, PhaseEnqueued, domain.StatusQueued, "", idx+1, len(s.queue), now, false)
	return EnqueueResult{
		Request:       req,
		Status:        domain.StatusQueued,
		QueuePosition: idx + 1,
		QueueDepth:    len(s.queue),
	}, nil
}

func (s *Scheduler) sortedIndexLocked(id string, now time.Time) int {
	order := append([]queued(nil), s.queue...)
	sort.SliceStable(order, func(i, j int) bool { return s.less(order[i], order[j], now) })
	for i, q := range order {
		if q.req.ID == id {
			return i
		}
	}
	return -1
}

// SnapshotOrder 返回当前决策顺序下的请求副本，供积压统计与测试断言。
func (s *Scheduler) SnapshotOrder() []domain.WakeRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	order := append([]queued(nil), s.queue...)
	sort.SliceStable(order, func(i, j int) bool { return s.less(order[i], order[j], now) })
	out := make([]domain.WakeRequest, len(order))
	for i, q := range order {
		out[i] = q.req
	}
	return out
}

// Next 取出下一个应唤醒的请求；队列为空或所有租户配额耗尽时返回 false。
func (s *Scheduler) Next() (domain.WakeRequest, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()

	for {
		s.sweepExpiredLocked(now)
		if len(s.queue) == 0 {
			return domain.WakeRequest{}, false
		}
		sort.SliceStable(s.queue, func(i, j int) bool { return s.less(s.queue[i], s.queue[j], now) })
		head := s.queue[0]
		cycle := s.cycleAt(now)
		t := s.tenant(head.req.TenantID, cycle)
		if t.remaining <= 0 {
			// 队首租户配额耗尽：寻找仍有配额的请求；都没有则本轮无法唤醒。
			found := -1
			for i, q := range s.queue {
				if s.tenant(q.req.TenantID, cycle).remaining > 0 {
					found = i
					break
				}
			}
			if found < 0 {
				return domain.WakeRequest{}, false
			}
			head = s.queue[found]
			t = s.tenant(head.req.TenantID, cycle)
		}

		t.used++
		t.remaining--
		starved := s.isStarved(head.req, now)
		wait := now.Sub(head.req.EnqueuedAt)
		req := head.req
		req.Status = domain.StatusWoken

		// 从队列移除并持久化。
		s.removeLocked(req.ID)
		delete(s.seen, req.DedupKey())
		s.persistPendingLocked()
		s.recordWoken(req)
		s.evidenceForRequest(req, PhaseDispatched, domain.StatusWoken, "", 1, len(s.queue)+1, now, starved, wait, t.remaining+1)
		return req, true
	}
}

func (s *Scheduler) removeLocked(id string) {
	for i, q := range s.queue {
		if q.req.ID == id {
			s.queue = append(s.queue[:i], s.queue[i+1:]...)
			return
		}
	}
}

func (s *Scheduler) sweepExpiredLocked(now time.Time) {
	kept := s.queue[:0]
	for _, q := range s.queue {
		if now.After(q.req.ExpiresAt) {
			req := q.req
			req.Status = domain.StatusExpired
			delete(s.seen, req.DedupKey())
			s.recordDeadLetter(req, "request expired before wake", now)
			s.evidenceForRequest(req, PhaseRejected, domain.StatusExpired, "expired", 0, len(s.queue), now, false, now.Sub(req.EnqueuedAt), 0)
			continue
		}
		kept = append(kept, q)
	}
	s.queue = kept
}

// Backlog 是积压快照的统计内容。
type Backlog struct {
	At               time.Time      `json:"at"`
	Total            int            `json:"total"`
	HighPriority     int            `json:"high_priority"`
	LowPriority      int            `json:"low_priority"`
	StarvedLow       int            `json:"starved_low"`
	OldestWaitMillis int64          `json:"oldest_wait_millis"`
	ByTenant         map[string]int `json:"by_tenant"`
}

// ComputeBacklog 计算事件积压与最久等待时长。
func (s *Scheduler) ComputeBacklog() Backlog {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	b := Backlog{At: now, ByTenant: map[string]int{}}
	var oldest time.Time
	for _, q := range s.queue {
		b.Total++
		if q.req.Priority == domain.PriorityHigh {
			b.HighPriority++
		} else {
			b.LowPriority++
		}
		if s.isStarved(q.req, now) {
			b.StarvedLow++
		}
		b.ByTenant[q.req.TenantID]++
		if oldest.IsZero() || q.req.EnqueuedAt.Before(oldest) {
			oldest = q.req.EnqueuedAt
		}
	}
	if !oldest.IsZero() {
		b.OldestWaitMillis = now.Sub(oldest).Milliseconds()
	}
	return b
}

// Depth 返回当前队列深度。
func (s *Scheduler) Depth() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.queue)
}
