package mock

import (
	"time"

	"alertmerge/internal/domain"
)

// Alerts 构造本地 mock 的重复告警：
// 案件 C-A 收到 4 条告警，覆盖 2 个任务；案件 C-B 收到 2 条告警，覆盖 1 个任务。
func Alerts(base time.Time) []domain.Alert {
	return []domain.Alert{
		{
			AlertID: "al-001", RootRequest: "root-77", Stage: "payment", Idempotency: "idem-9",
			TaskID: "task-1", Resource: "res-payment-1",
			Message:    "payment timeout on first attempt",
			OccurredAt: base,
		},
		{
			AlertID: "al-002", RootRequest: "root-77", Stage: "payment", Idempotency: "idem-9",
			TaskID: "task-1", Resource: "res-payment-1",
			Message:    "duplicate retry: payment timeout",
			OccurredAt: base.Add(30 * time.Second),
		},
		{
			AlertID: "al-003", RootRequest: "root-77", Stage: "payment", Idempotency: "idem-9",
			TaskID: "task-2", Resource: "res-payment-2",
			Message:    "same failure propagated to sibling task",
			OccurredAt: base.Add(45 * time.Second),
		},
		{
			AlertID: "al-004", RootRequest: "root-77", Stage: "payment", Idempotency: "idem-9",
			TaskID: "task-2", Resource: "res-payment-2",
			Message:    "duplicate retry: sibling task failure",
			OccurredAt: base.Add(60 * time.Second),
		},
		{
			AlertID: "al-005", RootRequest: "root-88", Stage: "inventory", Idempotency: "idem-3",
			TaskID: "task-3", Resource: "res-inventory-1",
			Message:    "inventory lock acquisition failed",
			OccurredAt: base.Add(90 * time.Second),
		},
		{
			AlertID: "al-006", RootRequest: "root-88", Stage: "inventory", Idempotency: "idem-3",
			TaskID: "task-3", Resource: "res-inventory-1",
			Message:    "duplicate retry: inventory lock failure",
			OccurredAt: base.Add(120 * time.Second),
		},
	}
}
