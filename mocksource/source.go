// Package mocksource 是本地 mock 事件源：产生突发事件流与重复通知，不访问网络。
package mocksource

import (
	"fmt"
	"sort"
	"sync/atomic"
	"time"

	"eventwake/domain"
)

// SourceName 标识 mock 来源，通知与事件都保留该来源字段。
const SourceName = "local-mock"

// Subscription 描述某个租户下智能体对事件的订阅。
type Subscription struct {
	TenantID string
	AgentID  string
	Priority domain.Priority
	Risk     domain.RiskLevel
}

func (s Subscription) key() string { return s.TenantID + "|" + s.AgentID }

// Source 是确定性的本地 mock 源。
type Source struct {
	name     string
	now      func() time.Time
	subs     map[string]Subscription
	notifSeq atomic.Int64
}

// New 创建 mock 源，clock 用于标记事件发生与通知接收时间。
func New(clock func() time.Time) *Source {
	if clock == nil {
		clock = time.Now
	}
	return &Source{name: SourceName, now: clock, subs: make(map[string]Subscription)}
}

// Subscribe 注册一个订阅，恢复后重新校验时使用。
func (s *Source) Subscribe(sub Subscription) {
	s.subs[sub.key()] = sub
}

// Lookup 返回订阅，第二个返回值表示订阅是否仍然有效。
func (s *Source) Lookup(tenantID, agentID string) (Subscription, bool) {
	sub, ok := s.subs[tenantID+"|"+agentID]
	return sub, ok
}

// IsSubscribed 实现 scheduler.Registry，用于恢复后重新校验。
func (s *Source) IsSubscribed(tenantID, agentID string) bool {
	_, ok := s.subs[tenantID+"|"+agentID]
	return ok
}

// Unsubscribe 撤销订阅，用于模拟恢复时旧请求对应的订阅已失效。
func (s *Source) Unsubscribe(tenantID, agentID string) {
	delete(s.subs, tenantID+"|"+agentID)
}

// Name 返回来源名称。
func (s *Source) Name() string { return s.name }

// Burst 为给定事件 ID 向所有订阅者一次性突发推送，并按 duplicates 重复投递。
// 每个通知都保留来源、事件版本；同一事件的重复通知拥有相同的事件 ID 与版本。
func (s *Source) Burst(eventID string, priority domain.Priority, risk domain.RiskLevel, duplicates int) []domain.Notification {
	now := s.now()
	out := make([]domain.Notification, 0, len(s.subs)*(duplicates+1))
	keys := make([]string, 0, len(s.subs))
	for k := range s.subs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		sub := s.subs[k]
		ev := domain.Event{
			ID:         eventID,
			Source:     s.name,
			TenantID:   sub.TenantID,
			AgentID:    sub.AgentID,
			Priority:   priority,
			Risk:       risk,
			Version:    1,
			OccurredAt: now,
		}
		for n := 0; n <= duplicates; n++ {
			s.notifSeq.Add(1)
			out = append(out, domain.Notification{
				ID:         fmt.Sprintf("ntf-%d", s.notifSeq.Load()),
				Event:      ev,
				Source:     s.name,
				ReceivedAt: now,
			})
		}
	}
	return out
}

// Stream 把突发通知逐条写入通道，模拟突发事件流。
func (s *Source) Stream(ch chan<- domain.Notification, batch []domain.Notification) {
	for _, n := range batch {
		ch <- n
	}
}
