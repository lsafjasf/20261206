package coordinator

import (
	"fmt"
	"time"

	"longtask/taskstore"
)

// Evaluation 是一次接管评估的结论与证据。
type Evaluation struct {
	ShouldTakeover  bool
	Reasons         []string
	Evidence        []taskstore.StallEvidence
	LeaseExpired    bool
	ProgressStalled bool
}

// Evaluate 结合三类信号判断是否应当接管：
//  1. 租赁期限：租约是否已过期（心跳缺失）；
//  2. 最近进展：距上次真实进展是否超过 ProgressTimeout（假活跃心跳不刷新进展）；
//  3. 子任务状态：运行中的子任务是否全部卡死（无更新且无成功产出）。
//
// 判定规则：
//   - 租约过期即应接管；
//   - 租约仍新鲜时，必须同时出现「进展停滞」且「运行中子任务全部卡死」才接管，
//     从而识别持续发送心跳、却没有任何真实进度的假活跃执行者。
func (c *Coordinator) Evaluate(taskID string) (*Evaluation, *taskstore.State, error) {
	now := c.clock.Now()
	st, err := c.store.Load(taskID)
	if err != nil {
		return nil, nil, err
	}
	ev := c.evaluateState(st, now)
	return ev, st, nil
}

func (c *Coordinator) evaluateState(st *taskstore.State, now time.Time) *Evaluation {
	ev := &Evaluation{}
	if st.Status != taskstore.StatusRunning {
		return ev
	}

	// 信号 1：租约期限。
	if st.LeaseExpiresAt != nil && now.After(*st.LeaseExpiresAt) {
		ev.LeaseExpired = true
		ev.Reasons = append(ev.Reasons, ReasonLeaseExpired)
		ev.Evidence = append(ev.Evidence, taskstore.StallEvidence{
			Kind:        ReasonLeaseExpired,
			Description: "当前时间已超过租约到期时间，期间没有收到心跳",
			ObservedAt:  now,
			Detail: map[string]any{
				"leaseExpiresAt": *st.LeaseExpiresAt,
				"overdueBy":      now.Sub(*st.LeaseExpiresAt).String(),
			},
		})
	}

	// 信号 2：最近真实进展。心跳只刷新 LastHeartbeatAt，不刷新 LastProgressAt。
	progressStalled := false
	if st.LastProgressAt == nil {
		progressStalled = true
		ev.Reasons = append(ev.Reasons, ReasonNoProgressEver)
		ev.Evidence = append(ev.Evidence, taskstore.StallEvidence{
			Kind:        ReasonNoProgressEver,
			Description: "任务自领取以来从未上报过真实进展",
			ObservedAt:  now,
			Detail: map[string]any{
				"lastHeartbeatAt": st.LastHeartbeatAt,
			},
		})
	} else if now.Sub(*st.LastProgressAt) > c.config.ProgressTimeout {
		progressStalled = true
		ev.Reasons = append(ev.Reasons, ReasonProgressStalled)
		ev.Evidence = append(ev.Evidence, taskstore.StallEvidence{
			Kind:        ReasonProgressStalled,
			Description: "距上次真实进展超过阈值；心跳可能仍在，但没有新进度",
			ObservedAt:  now,
			Detail: map[string]any{
				"lastProgressAt":  *st.LastProgressAt,
				"lastHeartbeatAt": st.LastHeartbeatAt,
				"idleFor":         now.Sub(*st.LastProgressAt).String(),
				"threshold":       c.config.ProgressTimeout.String(),
			},
		})
	}
	ev.ProgressStalled = progressStalled

	// 信号 3：子任务状态。统计运行中但长期无更新的卡死子任务。
	running := 0
	stuck := 0
	for i := range st.Subtasks {
		sub := &st.Subtasks[i]
		if sub.Status != taskstore.SubRunning {
			continue
		}
		running++
		reference := sub.UpdatedAt
		if reference == nil {
			reference = sub.StartedAt
		}
		if reference != nil && now.Sub(*reference) > c.config.SubtaskTimeout {
			stuck++
			ev.Evidence = append(ev.Evidence, taskstore.StallEvidence{
				Kind:        ReasonSubtaskStuck,
				Description: "运行中的子任务超过阈值没有任何更新",
				SubtaskID:   sub.ID,
				ObservedAt:  now,
				Detail: map[string]any{
					"lastUpdate": reference,
					"stuckFor":   now.Sub(*reference).String(),
					"threshold":  c.config.SubtaskTimeout.String(),
					"attempts":   sub.Attempts,
				},
			})
		}
	}
	allStuck := running > 0 && stuck == running
	if allStuck {
		ev.Reasons = append(ev.Reasons, ReasonSubtasksAllStuck)
	}

	ev.ShouldTakeover = ev.LeaseExpired || (progressStalled && allStuck)
	return ev
}

// Takeover 由新执行者接管任务：fencing token 单调递增，旧 token 立即失效。
// 停滞证据与接管记录一并持久化，便于事后核对。
func (c *Coordinator) Takeover(taskID, newWorker string) (*taskstore.State, *Evaluation, error) {
	now := c.clock.Now()
	var ev *Evaluation
	st, err := c.store.Mutate(taskID, func(st *taskstore.State) error {
		if st.Status != taskstore.StatusRunning {
			return fmt.Errorf("%w: task is %s", ErrNotRunning, st.Status)
		}
		ev = c.evaluateState(st, now)

		fromToken := st.FencingToken
		newToken := fromToken + 1
		record := taskstore.TakeoverRecord{
			FromOwner:       st.Owner,
			ToOwner:         newWorker,
			FromFencing:     fromToken,
			NewFencing:      newToken,
			At:              now,
			Reasons:         ev.Reasons,
			Evidence:        ev.Evidence,
			LeaseExpired:    ev.LeaseExpired,
			LeaseExpiresAt:  st.LeaseExpiresAt,
			ProgressStalled: ev.ProgressStalled,
		}

		// 保留可核对的停滞原因（累积，不覆盖历史）。
		st.StallReasons = append(st.StallReasons, ev.Evidence...)
		st.TakeoverLog = append(st.TakeoverLog, record)

		// 运行中的子任务回退为 pending，等待新执行者从未完成位点恢复。
		for i := range st.Subtasks {
			if st.Subtasks[i].Status == taskstore.SubRunning {
				st.Subtasks[i].Status = taskstore.SubPending
				st.Subtasks[i].Owner = ""
			}
		}

		st.Owner = newWorker
		st.FencingToken = newToken
		st.LeaseExpiresAt = ptrTime(now.Add(c.config.LeaseDuration))
		st.LastHeartbeatAt = ptrTime(now)
		// LastProgressAt 保持旧值：停滞证据必须真实反映历史。
		st.UpdatedAt = now

		addReceipt(st, taskstore.Receipt{
			Action:       taskstore.ReceiptTakeover,
			At:           now,
			Worker:       newWorker,
			FencingToken: newToken,
			Accepted:     true,
			Detail: map[string]any{
				"fromOwner":   record.FromOwner,
				"fromFencing": fromToken,
				"reasons":     ev.Reasons,
			},
		})
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	return st, ev, nil
}

// ResumeItem 是恢复时需要继续处理的一个子任务，并携带已完成的读取位点。
type ResumeItem struct {
	SubtaskID  string
	Checkpoint string
	Offset     int64
	Attempts   int
}

// Recover 返回新执行者应复用的未完成读取：
// 已成功的子任务跳过；未完成的子任务带上 checkpoint，从断点继续而非从头读取。
func (c *Coordinator) Recover(taskID string, token int64) ([]ResumeItem, *taskstore.State, error) {
	now := c.clock.Now()
	var items []ResumeItem
	st, err := c.store.Mutate(taskID, func(st *taskstore.State) error {
		if err := checkFencing(st, token); err != nil {
			return err
		}
		for i := range st.Subtasks {
			sub := &st.Subtasks[i]
			if sub.Status == taskstore.SubSucceeded {
				continue
			}
			offset := st.GlobalOffset
			checkpoint := sub.Checkpoint
			if checkpoint == "" {
				// 复用此前已完成读取累积的全局位点，避免从头重读。
				checkpoint = formatOffset(offset)
			}
			items = append(items, ResumeItem{
				SubtaskID:  sub.ID,
				Checkpoint: checkpoint,
				Offset:     offset,
				Attempts:   sub.Attempts,
			})
		}
		st.UpdatedAt = now
		addReceipt(st, taskstore.Receipt{
			Action:       taskstore.ReceiptRecover,
			At:           now,
			Worker:       st.Owner,
			FencingToken: token,
			Accepted:     true,
			Detail: map[string]any{
				"resumeCount":       len(items),
				"reusingCheckpoint": countCheckpoints(items),
			},
		})
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	return items, st, nil
}

func countCheckpoints(items []ResumeItem) int {
	n := 0
	for _, it := range items {
		if it.Checkpoint != "" {
			n++
		}
	}
	return n
}
