package coordinator

import (
	"fmt"

	"longtask/taskstore"
)

// Lease 是一次成功获取/接管租赁后返回的句柄。
type Lease struct {
	TaskID         string
	Owner          string
	FencingToken   int64
	LeaseExpiresAt string
}

// Acquire 由首个执行者领取待运行任务，分配 owner 与首个 fencing token。
func (c *Coordinator) Acquire(taskID, worker string) (*taskstore.State, error) {
	now := c.clock.Now()
	return c.store.Mutate(taskID, func(st *taskstore.State) error {
		if st.Status != taskstore.StatusPending {
			return fmt.Errorf("task %s is %s, cannot acquire", taskID, st.Status)
		}
		st.Status = taskstore.StatusRunning
		st.Owner = worker
		st.FencingToken = 1
		st.LeaseExpiresAt = ptrTime(now.Add(c.config.LeaseDuration))
		st.LastHeartbeatAt = ptrTime(now)
		st.UpdatedAt = now
		addReceipt(st, taskstore.Receipt{
			Action:       taskstore.ReceiptAcquire,
			At:           now,
			Worker:       worker,
			FencingToken: 1,
			Accepted:     true,
			Detail: map[string]any{
				"leaseExpiresAt": st.LeaseExpiresAt,
			},
		})
		return nil
	})
}

// Heartbeat 仅续租并刷新心跳时间，不推进 LastProgressAt。
// 相同 requestID 的重复心跳返回同一条回执且不会二次延长租约。
func (c *Coordinator) Heartbeat(taskID, worker string, token int64, requestID string) (taskstore.Receipt, *taskstore.State, error) {
	if requestID == "" {
		requestID = newRequestID()
	}
	now := c.clock.Now()
	var receipt taskstore.Receipt
	var retErr error
	duplicate := false
	st, err := c.store.Mutate(taskID, func(st *taskstore.State) error {
		if err := checkFencing(st, token); err != nil {
			reason := rejectTaskNotRunning
			if err == ErrFencing {
				reason = rejectFencingMismatch
			}
			receipt = rejectReceipt(taskstore.ReceiptHeartbeat, worker, token, requestID, reason, now)
			addReceipt(st, receipt)
			receipt = st.Receipts[len(st.Receipts)-1]
			st.UpdatedAt = now
			retErr = err
			return nil
		}
		// 幂等：重复心跳直接回放原回执，不再续租。
		if id, ok := st.SeenRequests[requestID]; ok {
			receipt = st.Receipts[id-1]
			duplicate = true
			return nil
		}
		st.LastHeartbeatAt = ptrTime(now)
		st.LeaseExpiresAt = ptrTime(now.Add(c.config.LeaseDuration))
		st.UpdatedAt = now
		receipt = taskstore.Receipt{
			Action:       taskstore.ReceiptHeartbeat,
			At:           now,
			Worker:       worker,
			FencingToken: token,
			RequestID:    requestID,
			Accepted:     true,
			Detail: map[string]any{
				"leaseExpiresAt": st.LeaseExpiresAt,
			},
		}
		addReceipt(st, receipt)
		receipt = st.Receipts[len(st.Receipts)-1]
		return nil
	})
	if retErr != nil {
		return receipt, st, retErr
	}
	receipt.Duplicate = duplicate
	return receipt, st, err
}

// ReportProgress 上报真实进展，同时续租。只有进展才刷新 LastProgressAt。
func (c *Coordinator) ReportProgress(taskID, worker string, token int64, detail map[string]any) (taskstore.Receipt, error) {
	now := c.clock.Now()
	var receipt taskstore.Receipt
	var retErr error
	_, err := c.store.Mutate(taskID, func(st *taskstore.State) error {
		if err := checkFencing(st, token); err != nil {
			reason := rejectTaskNotRunning
			if err == ErrFencing {
				reason = rejectFencingMismatch
			}
			receipt = rejectReceipt(taskstore.ReceiptProgress, worker, token, newRequestID(), reason, now)
			addReceipt(st, receipt)
			st.UpdatedAt = now
			retErr = err
			return nil
		}
		st.LastProgressAt = ptrTime(now)
		st.LastHeartbeatAt = ptrTime(now)
		st.LeaseExpiresAt = ptrTime(now.Add(c.config.LeaseDuration))
		st.UpdatedAt = now
		receipt = taskstore.Receipt{
			Action:       taskstore.ReceiptProgress,
			At:           now,
			Worker:       worker,
			FencingToken: token,
			Accepted:     true,
			Detail:       detail,
		}
		addReceipt(st, receipt)
		return nil
	})
	if retErr != nil {
		return receipt, retErr
	}
	return receipt, err
}

// StartSubtask 标记某子任务开始读取/处理。
func (c *Coordinator) StartSubtask(taskID, worker string, token int64, subtaskID string) error {
	now := c.clock.Now()
	var retErr error
	_, err := c.store.Mutate(taskID, func(st *taskstore.State) error {
		if err := checkFencing(st, token); err != nil {
			r := rejectReceipt(taskstore.ReceiptSubtask, worker, token, newRequestID(), rejectFencingMismatch, now)
			if err == ErrNotRunning {
				r.Reason = rejectTaskNotRunning
			}
			addReceipt(st, r)
			st.UpdatedAt = now
			retErr = err
			return nil
		}
		idx := findSubtask(st, subtaskID)
		if idx < 0 {
			return fmt.Errorf("%w: %s", errUnknownSubtask, subtaskID)
		}
		sub := &st.Subtasks[idx]
		if sub.Status == taskstore.SubSucceeded || sub.Status == taskstore.SubFailed {
			return fmt.Errorf("%w: %s", errSubtaskFinished, subtaskID)
		}
		sub.Status = taskstore.SubRunning
		sub.Owner = worker
		sub.Attempts++
		sub.StartedAt = ptrTime(now)
		sub.UpdatedAt = ptrTime(now)
		st.UpdatedAt = now
		return nil
	})
	if retErr != nil {
		return retErr
	}
	return err
}

// WriteSubtaskResult 回写子任务结果并记录读取位点（checkpoint）。
// 迟到的旧执行者回写会因 fencing token 不匹配而被拒绝并留下回执。
func (c *Coordinator) WriteSubtaskResult(taskID, worker string, token int64, subtaskID string, offset int64, result any, subErr error) (taskstore.Receipt, error) {
	now := c.clock.Now()
	var receipt taskstore.Receipt
	var retErr error
	_, err := c.store.Mutate(taskID, func(st *taskstore.State) error {
		if err := checkFencing(st, token); err != nil {
			reason := rejectTaskNotRunning
			if err == ErrFencing {
				reason = rejectFencingMismatch
			}
			receipt = rejectReceipt(taskstore.ReceiptSubtask, worker, token, newRequestID(), reason, now)
			receipt.Detail = map[string]any{
				"subtaskId":        subtaskID,
				"currentFencing":   st.FencingToken,
				"presentedFencing": token,
			}
			addReceipt(st, receipt)
			st.UpdatedAt = now
			retErr = err
			return nil
		}
		idx := findSubtask(st, subtaskID)
		if idx < 0 {
			receipt = rejectReceipt(taskstore.ReceiptSubtask, worker, token, newRequestID(), rejectUnknownSubtask, now)
			addReceipt(st, receipt)
			st.UpdatedAt = now
			return fmt.Errorf("%w: %s", errUnknownSubtask, subtaskID)
		}
		sub := &st.Subtasks[idx]
		if sub.Status == taskstore.SubSucceeded || sub.Status == taskstore.SubFailed {
			receipt = rejectReceipt(taskstore.ReceiptSubtask, worker, token, newRequestID(), rejectSubtaskDone, now)
			addReceipt(st, receipt)
			st.UpdatedAt = now
			return fmt.Errorf("%w: %s", errSubtaskFinished, subtaskID)
		}
		sub.Checkpoint = formatOffset(offset)
		if offset > st.GlobalOffset {
			st.GlobalOffset = offset
		}
		sub.UpdatedAt = ptrTime(now)
		sub.Result = result
		if subErr != nil {
			sub.Status = taskstore.SubFailed
			sub.LastError = subErr.Error()
		} else {
			sub.Status = taskstore.SubSucceeded
		}
		// 子任务产出真实进展。
		st.LastProgressAt = ptrTime(now)
		st.LastHeartbeatAt = ptrTime(now)
		st.LeaseExpiresAt = ptrTime(now.Add(c.config.LeaseDuration))
		st.UpdatedAt = now
		receipt = taskstore.Receipt{
			Action:       taskstore.ReceiptSubtask,
			At:           now,
			Worker:       worker,
			FencingToken: token,
			Accepted:     true,
			Detail: map[string]any{
				"subtaskId":  subtaskID,
				"offset":     offset,
				"checkpoint": sub.Checkpoint,
				"status":     sub.Status,
			},
		}
		addReceipt(st, receipt)
		return nil
	})
	if retErr != nil {
		return receipt, retErr
	}
	return receipt, err
}

// Complete 在全部子任务成功后由当前租赁持有者结束任务。
func (c *Coordinator) Complete(taskID, worker string, token int64) error {
	now := c.clock.Now()
	var retErr error
	_, err := c.store.Mutate(taskID, func(st *taskstore.State) error {
		if err := checkFencing(st, token); err != nil {
			r := rejectReceipt(taskstore.ReceiptComplete, worker, token, newRequestID(), rejectFencingMismatch, now)
			if err == ErrNotRunning {
				r.Reason = rejectTaskNotRunning
			}
			addReceipt(st, r)
			st.UpdatedAt = now
			retErr = err
			return nil
		}
		for _, sub := range st.Subtasks {
			if sub.Status != taskstore.SubSucceeded {
				return fmt.Errorf("cannot complete: subtask %s is %s", sub.ID, sub.Status)
			}
		}
		st.Status = taskstore.StatusCompleted
		st.LeaseExpiresAt = nil
		st.UpdatedAt = now
		addReceipt(st, taskstore.Receipt{
			Action:       taskstore.ReceiptComplete,
			At:           now,
			Worker:       worker,
			FencingToken: token,
			Accepted:     true,
		})
		return nil
	})
	if retErr != nil {
		return retErr
	}
	return err
}

func findSubtask(st *taskstore.State, id string) int {
	for i := range st.Subtasks {
		if st.Subtasks[i].ID == id {
			return i
		}
	}
	return -1
}
