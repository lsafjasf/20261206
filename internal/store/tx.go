package store

import (
	"sort"
	"time"

	"arbiter/internal/domain"
)

// Tx 在写事务内暴露可变集合与投递方法。
type Tx struct {
	s *Store
}

// Items 返回可变仲裁项集合。
func (tx *Tx) Items() map[string]*domain.Item { return tx.s.items }

// Sessions 返回可变会话集合。
func (tx *Tx) Sessions() map[string]*domain.Session { return tx.s.sessions }

// Item 按键查找仲裁项，不存在返回 nil。
func (tx *Tx) Item(key domain.ChainKey) *domain.Item {
	return tx.s.items[KeyOf(key)]
}

// Session 按 ID 查找会话。
func (tx *Tx) Session(id string) *domain.Session {
	return tx.s.sessions[id]
}

// PutItem 写入或替换仲裁项。
func (tx *Tx) PutItem(item *domain.Item) {
	tx.s.items[KeyOf(item.Key)] = item
}

// PutSession 写入或替换会话。
func (tx *Tx) PutSession(session *domain.Session) {
	tx.s.sessions[session.ID] = session
}

// Publish 追加一条投递消息；消息会随状态一起持久化并写入 outbox.json。
func (tx *Tx) Publish(kind domain.OutboxKind, key domain.ChainKey, oldValue, payload interface{}) domain.OutboxEntry {
	entry := domain.OutboxEntry{
		ID:          tx.s.NewID("msg"),
		Kind:        kind,
		Key:         key,
		OldValue:    oldValue,
		Payload:     payload,
		PublishedAt: tx.now(),
	}
	tx.s.outbox = append(tx.s.outbox, entry)
	return entry
}

// NewID 生成带前缀的唯一 ID。
func (tx *Tx) NewID(prefix string) string { return tx.s.NewID(prefix) }

// now 返回 UTC 当前时间。
func (tx *Tx) now() time.Time { return time.Now().UTC() }

// SortedItemKeys 返回稳定顺序的仲裁项键。
func SortedItemKeys(items map[string]*domain.Item) []string {
	keys := make([]string, 0, len(items))
	for k := range items {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
