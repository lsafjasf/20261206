package coordinator

import (
	"fmt"
	"time"
)

// AcquireLease grants a free lease or blocks on the holder. A blocking wait
// that would create a cycle keeps the block reason (so the wait graph still
// shows the cycle) and returns DeadlockError for the caller to handle.
// ttl <= 0 means the lease has no expiry; timeout <= 0 means the wait itself
// never expires (use CancelTask to release downstream waits).
func (e *Engine) AcquireLease(taskID, leaseName, reason string, ttl, waitTimeout time.Duration) error {
	e.mu.Lock()
	defer e.mu.Unlock()

	task, ok := e.tasks[taskID]
	if !ok {
		return fmt.Errorf("%w: task %s", ErrNotFound, taskID)
	}

	if lease, held := e.leases[leaseName]; held && lease.Holder == taskID {
		return nil
	}

	now := e.clock.Now()
	if holder := e.leaseHolderLocked(leaseName); holder == "" {
		e.grantLocked(task, leaseName, ttl, now)
		return e.persistLocked()
	}

	block := &BlockReason{
		TaskID:     taskID,
		WaitsFor:   e.leaseHolderLocked(leaseName),
		Reason:     reason,
		HeldLeases: append([]string{}, task.HeldLeases...),
		Since:      now,
	}
	if waitTimeout > 0 {
		block.Deadline = now.Add(waitTimeout)
	}
	e.blocks[taskID] = block
	task.Status = StatusWaiting
	task.WaitingFor = leaseName
	task.UpdatedAt = now

	report := e.analyzeLocked()
	if report.Deadlocked {
		// Keep the wait edge and block reason so the wait graph continues to
		// reflect the cycle; the caller must resolve it explicitly.
		if perr := e.persistLocked(); perr != nil {
			return perr
		}
		return &DeadlockError{
			Nodes:   report.Cycles[0].Nodes,
			Path:    report.Cycles[0].Path,
			Message: report.Cycles[0].Edges[0].Reason,
		}
	}
	return e.persistLocked()
}

func (e *Engine) leaseHolderLocked(name string) string {
	if lease, ok := e.leases[name]; ok && lease.Holder != "" {
		return lease.Holder
	}
	return ""
}

func (e *Engine) grantLocked(task *Task, name string, ttl time.Duration, now time.Time) {
	task.HeldLeases = append(task.HeldLeases, name)
	task.Status = StatusRunning
	task.WaitingFor = ""
	task.UpdatedAt = now
	lease := &Lease{Name: name, Holder: task.ID, AcquiredAt: now}
	if ttl > 0 {
		lease.ExpiresAt = now.Add(ttl)
	}
	e.leases[name] = lease
}

// ReleaseLease frees one lease and wakes tasks blocked on its holder.
func (e *Engine) ReleaseLease(taskID, leaseName, kind, detail string) error {
	e.mu.Lock()
	defer e.mu.Unlock()

	task, ok := e.tasks[taskID]
	if !ok {
		return fmt.Errorf("%w: task %s", ErrNotFound, taskID)
	}

	lease, ok := e.leases[leaseName]
	if !ok || lease.Holder != taskID {
		return fmt.Errorf("%w: lease %s held by %s", ErrNotFound, leaseName, taskID)
	}

	woken := e.releaseLeaseLocked(lease, task, now(e))
	res := e.recordResolutionLocked(kind, taskID, []string{leaseName}, detail)
	res.WakeUps = woken
	if err := e.persistLocked(); err != nil {
		return err
	}
	return nil
}

func now(e *Engine) time.Time { return e.clock.Now() }

// releaseLeaseLocked removes the lease and promotes every waiter whose target
// becomes runnable, then grants the lease to the longest-waiting task.
func (e *Engine) releaseLeaseLocked(lease *Lease, _ *Task, at time.Time) []string {
	name := lease.Name
	delete(e.leases, name)

	var woken []string
	waiter := e.pickWaiterForLeaseLocked(name)
	if waiter != nil {
		delete(e.blocks, waiter.ID)
		e.grantLocked(waiter, name, 0, at)
		woken = append(woken, waiter.ID)
	}
	return woken
}

// pickWaiterForLeaseLocked chooses the earliest waiter on lease name.
func (e *Engine) pickWaiterForLeaseLocked(leaseName string) *Task {
	var best *Task
	var bestSince time.Time
	for _, block := range e.blocks {
		task := e.tasks[block.TaskID]
		if task.WaitingFor != leaseName {
			continue
		}
		if best == nil || block.Since.Before(bestSince) ||
			(block.Since.Equal(bestSince) && block.TaskID < best.ID) {
			best, bestSince = task, block.Since
		}
	}
	return best
}

// CompleteTask releases every held lease and marks the task completed.
func (e *Engine) CompleteTask(taskID, detail string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	task, ok := e.tasks[taskID]
	if !ok {
		return fmt.Errorf("%w: task %s", ErrNotFound, taskID)
	}

	released := append([]string{}, task.HeldLeases...)
	at := e.clock.Now()
	for _, name := range released {
		if lease, ok := e.leases[name]; ok {
			e.releaseLeaseLocked(lease, task, at)
		}
	}
	task.Status = StatusCompleted
	task.Detail = detail
	task.UpdatedAt = at
	e.recordResolutionLocked("complete", taskID, released, detail)
	return e.persistLocked()
}

func removeString(items []string, target string) []string {
	out := items[:0]
	for _, item := range items {
		if item != target {
			out = append(out, item)
		}
	}
	return out
}
