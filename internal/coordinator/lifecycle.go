package coordinator

import (
	"fmt"
	"sort"
	"time"
)

// CancelTask performs a human-initiated cancellation: the task releases all
// leases, downstream waiters are woken or propagated, and a resolution record
// is persisted with the new version.
func (e *Engine) CancelTask(taskID, detail string) (*Resolution, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	task, ok := e.tasks[taskID]
	if !ok {
		return nil, fmt.Errorf("%w: task %s", ErrNotFound, taskID)
	}

	released := append([]string{}, task.HeldLeases...)
	at := e.clock.Now()
	woken := e.releaseAllLocked(task, at)

	if block, waiting := e.blocks[taskID]; waiting {
		block.TimedOut = false
		delete(e.blocks, taskID)
	}
	task.Status = StatusCancelled
	task.WaitingFor = ""
	task.UpdatedAt = at

	res := e.recordResolutionLocked("cancel", taskID, released, detail)
	res.WakeUps = woken
	if err := e.persistLocked(); err != nil {
		return nil, err
	}
	return res, nil
}

// releaseAllLocked frees every lease held by task and wakes waiters. Waiters
// whose target lease is granted to another waiter remain blocked on it.
func (e *Engine) releaseAllLocked(task *Task, at time.Time) []string {
	wakeSet := map[string]struct{}{}
	for _, name := range append([]string{}, task.HeldLeases...) {
		lease, ok := e.leases[name]
		if !ok {
			continue
		}
		for _, id := range e.releaseLeaseLocked(lease, task, at) {
			wakeSet[id] = struct{}{}
		}
	}
	task.HeldLeases = []string{}

	var woken []string
	for id := range wakeSet {
		if _, stillBlocked := e.blocks[id]; !stillBlocked {
			woken = append(woken, id)
		}
	}
	sort.Strings(woken)
	return woken
}

// ProcessTimeouts marks every wait past its deadline as timed out, releases
// the blocked task's own leases and wakes downstream waiters.
func (e *Engine) ProcessTimeouts() ([]Resolution, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	now := e.clock.Now()

	var timedOut []string
	for id, block := range e.blocks {
		if !block.Deadline.IsZero() && !now.Before(block.Deadline) {
			timedOut = append(timedOut, id)
		}
	}

	var out []Resolution
	for _, id := range timedOut {
		task := e.tasks[id]
		block := e.blocks[id]
		block.TimedOut = true
		released := append([]string{}, task.HeldLeases...)
		woken := e.releaseAllLocked(task, now)
		delete(e.blocks, id)
		task.Status = StatusFailed
		task.WaitingFor = ""
		task.UpdatedAt = now
		res := e.recordResolutionLocked("timeout", id, released,
			"wait deadline "+block.Deadline.Format(time.RFC3339Nano)+" exceeded")
		res.WakeUps = woken
		out = append(out, *res)
	}
	if len(out) > 0 {
		if err := e.persistLocked(); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// ExpireLeases releases leases whose TTL elapsed and wakes their waiters.
func (e *Engine) ExpireLeases() ([]Resolution, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	now := e.clock.Now()

	var out []Resolution
	for name, lease := range e.leases {
		if lease.ExpiresAt.IsZero() || now.Before(lease.ExpiresAt) {
			continue
		}
		holder := e.tasks[lease.Holder]
		woken := e.releaseLeaseLocked(lease, holder, now)
		holder.HeldLeases = removeString(holder.HeldLeases, name)
		res := e.recordResolutionLocked("expire", lease.Holder,
			[]string{name}, "lease ttl expired")
		res.WakeUps = woken
		out = append(out, *res)
	}
	if len(out) > 0 {
		if err := e.persistLocked(); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// Resume reactivates an interrupted/cancelled task only from a safe checkpoint.
func (e *Engine) Resume(taskID, checkpointID, detail string) (*Task, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	task, ok := e.tasks[taskID]
	if !ok {
		return nil, fmt.Errorf("%w: task %s", ErrNotFound, taskID)
	}

	var cp *Checkpoint
	for i := range task.Checkpoints {
		if task.Checkpoints[i].ID == checkpointID {
			cp = &task.Checkpoints[i]
			break
		}
	}
	if cp == nil || !cp.Safe {
		return nil, fmt.Errorf("%w: task %s checkpoint %s", ErrIllegalResume, taskID, checkpointID)
	}

	task.Status = StatusRunning
	task.LastCheckpointID = cp.ID
	task.UpdatedAt = e.clock.Now()
	task.Detail = detail
	e.recordResolutionLocked("resume", taskID, nil, "resumed from safe checkpoint "+cp.ID)
	if err := e.persistLocked(); err != nil {
		return nil, err
	}
	return cloneTask(task), nil
}

func (e *Engine) recordResolutionLocked(kind, taskID string, released []string, detail string) *Resolution {
	res := &Resolution{
		ID:         e.nextID("res"),
		Kind:       kind,
		TaskID:     taskID,
		Released:   append([]string{}, released...),
		WakeUps:    []string{},
		Detail:     detail,
		ResolvedAt: e.clock.Now(),
		Version:    e.version + 1,
	}
	e.resolutions = append(e.resolutions, *res)
	return &e.resolutions[len(e.resolutions)-1]
}
