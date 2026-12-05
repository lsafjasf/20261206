package external

import (
	"context"
	"sync"
	"time"

	"reconcile/internal/domain"
)

// Submitter 抽象外部系统提交动作，便于在服务层替换为真实 HTTP 客户端。
type Submitter interface {
	Submit(ctx context.Context, requestID, idemKey string, run int) (domain.ExternalStatus, error)
	Query(ctx context.Context, requestID, idemKey string) (domain.ExternalRecord, error)
}

// CallbackHandler 是外部系统投递回包时的本地回调入口。
type CallbackHandler func(event domain.CallbackEvent)

// Config 控制 mock 行为：延迟回包与重复回包次数。
type Config struct {
	CallbackDelay  time.Duration // 首次回包延迟
	DuplicateDelay time.Duration // 重复回包相对首次回包的额外延迟
	DuplicateCount int           // 额外重复回包次数（0 表示不重复）
	SubmitFailRun  int           // 大于 0 时，该运行编号的提交直接失败
	QueryFail      bool          // 为 true 时查询接口返回错误
	CallbackFail   bool          // 为 true 时回包投递失败终态而非成功
}

// MockService 是进程内的外部系统模拟器。
// 它保留每次提交的运行编号、处理状态与全部回包历史。
type MockService struct {
	mu      sync.Mutex
	cfg     Config
	records map[string]*domain.ExternalRecord
	events  map[string][]domain.CallbackEvent
	handler CallbackHandler
	now     func() time.Time
}

func NewMockService(cfg Config, handler CallbackHandler) *MockService {
	return &MockService{
		cfg:     cfg,
		records: map[string]*domain.ExternalRecord{},
		events:  map[string][]domain.CallbackEvent{},
		handler: handler,
		now:     time.Now,
	}
}

func key(requestID, idemKey string) string {
	return requestID + "|" + idemKey
}

// Submit 模拟外部提交：同一幂等键重复提交返回既有记录，不产生新副作用。
func (m *MockService) Submit(ctx context.Context, requestID, idemKey string, run int) (domain.ExternalStatus, error) {
	m.mu.Lock()
	if m.cfg.SubmitFailRun > 0 && run == m.cfg.SubmitFailRun {
		m.mu.Unlock()
		return "", ErrSubmitFailed
	}
	k := key(requestID, idemKey)
	if rec, ok := m.records[k]; ok {
		status := rec.Status
		m.mu.Unlock()
		return status, nil
	}
	rec := &domain.ExternalRecord{
		RequestID:      requestID,
		IdempotencyKey: idemKey,
		Status:         domain.ExtPending,
		Run:            run,
		UpdatedAt:      m.now(),
	}
	m.records[k] = rec
	m.mu.Unlock()

	m.scheduleCallbacks(requestID, idemKey, run)
	return domain.ExtPending, nil
}

// scheduleCallbacks 安排首次延迟回包以及后续重复回包。
func (m *MockService) scheduleCallbacks(requestID, idemKey string, run int) {
	total := 1 + m.cfg.DuplicateCount
	for i := 0; i < total; i++ {
		delay := m.cfg.CallbackDelay + time.Duration(i)*m.cfg.DuplicateDelay
		go func(attempt int, wait time.Duration) {
			time.Sleep(wait)
			m.deliver(requestID, idemKey, run, attempt)
		}(i, delay)
	}
}

func (m *MockService) deliver(requestID, idemKey string, run, attempt int) {
	status := domain.ExtSuccess
	m.mu.Lock()
	if m.cfg.CallbackFail {
		status = domain.ExtFailed
	}
	m.mu.Unlock()
	event := domain.CallbackEvent{
		RequestID:      requestID,
		IdempotencyKey: idemKey,
		Run:            run,
		Status:         status,
		DeliveredAt:    m.now(),
	}
	m.mu.Lock()
	k := key(requestID, idemKey)
	rec, ok := m.records[k]
	if !ok {
		m.mu.Unlock()
		return
	}
	rec.Status = status
	rec.CallbackCount++
	rec.UpdatedAt = m.now()
	m.events[k] = append(m.events[k], event)
	handler := m.handler
	m.mu.Unlock()

	if handler != nil {
		handler(event)
	}
}

// Query 返回外部真实记录；记录不存在时返回 ErrNotFound。
func (m *MockService) Query(ctx context.Context, requestID, idemKey string) (domain.ExternalRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.cfg.QueryFail {
		return domain.ExternalRecord{}, ErrQueryFailed
	}
	rec, ok := m.records[key(requestID, idemKey)]
	if !ok {
		return domain.ExternalRecord{}, ErrNotFound
	}
	return *rec, nil
}

// Events 返回某记录收到的全部回包，用于测试验证重复回包被完整保留。
func (m *MockService) Events(requestID, idemKey string) []domain.CallbackEvent {
	m.mu.Lock()
	defer m.mu.Unlock()
	events := m.events[key(requestID, idemKey)]
	return append([]domain.CallbackEvent(nil), events...)
}

// MarkFailed 供测试/运维将外部记录置为失败终态。
func (m *MockService) MarkFailed(requestID, idemKey string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if rec, ok := m.records[key(requestID, idemKey)]; ok {
		rec.Status = domain.ExtFailed
		rec.UpdatedAt = m.now()
	}
}

// MarkSuccess 供测试/运维将外部记录置为成功终态，模拟外部已成功但本地尚未感知。
func (m *MockService) MarkSuccess(requestID, idemKey string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if rec, ok := m.records[key(requestID, idemKey)]; ok {
		rec.Status = domain.ExtSuccess
		rec.UpdatedAt = m.now()
	}
}
