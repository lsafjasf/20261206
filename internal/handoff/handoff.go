package handoff

import (
	"context"
	"time"
)

// InitiateHandoffInput describes a handoff request from the current owner.
type InitiateHandoffInput struct {
	TaskID string
	From   Executor
	To     Executor
	Reason string
}

// InitiateHandoff builds a leased package migrating every draft, attachment
// and pending approval, freezes goal/memory/checkpoint values, then delivers.
// A delivery failure leaves the package in "failed" and allows RetryHandoff.
func (s *Service) InitiateHandoff(ctx context.Context, in InitiateHandoffInput) (*HandoffPackage, error) {
	if in.TaskID == "" || in.From.ID == "" || in.To.ID == "" {
		return nil, newError(CodeInvalidInput, "taskId, from and to are required")
	}
	task, err := s.store.GetTask(ctx, in.TaskID)
	if err != nil {
		return nil, err
	}
	if task.State != StateActive {
		return nil, newError(CodeHandoffInFlight,
			"task already has an active or completed handoff")
	}
	if task.Owner.ID != in.From.ID || task.Owner.Session != in.From.Session {
		return nil, s.reject(ctx, task, in.From,
			"only the active owner can initiate a handoff")
	}

	now := s.clock.Now()
	pkg := s.buildPackage(task, in, now)

	// Flip the task to handing_off before delivery so the old executor's
	// subsequent writes are rejected even if delivery is slow or fails.
	task.State = StateHandingOff
	task.ActiveHandoff = pkg.ID
	task.ActiveLease = &pkg.Lease
	task.UpdatedAt = now
	task.HandoffIDs = append(task.HandoffIDs, pkg.ID)
	if err := s.store.SaveHandoff(ctx, pkg); err != nil {
		return nil, err
	}
	if err := s.store.SaveTask(ctx, task); err != nil {
		return nil, err
	}
	if _, err := s.store.AppendEvent(ctx, Event{
		Time:      now,
		TaskID:    task.ID,
		HandoffID: pkg.ID,
		Actor:     in.From,
		Type:      EvHandoffInitiated,
		Detail: map[string]any{
			"to":           in.To.ID,
			"leaseExpires": pkg.Lease.ExpiresAt,
			"drafts":       len(pkg.Drafts),
			"attachments":  len(pkg.Attachments),
			"approvals":    len(pkg.Approvals),
		},
	}); err != nil {
		return nil, err
	}

	s.deliver(ctx, pkg)
	if err := s.store.SaveHandoff(ctx, pkg); err != nil {
		return nil, err
	}
	return pkg, nil
}

// buildPackage assembles the full transfer unit and freezes the snapshot.
func (s *Service) buildPackage(task *Task, in InitiateHandoffInput, now time.Time) *HandoffPackage {
	lease := Lease{
		Token:     newToken(),
		Receiver:  in.To,
		GrantedAt: now,
		ExpiresAt: now.Add(s.leaseTTL),
	}
	return &HandoffPackage{
		ID:          newToken(),
		TaskID:      task.ID,
		From:        in.From,
		To:          in.To,
		Reason:      in.Reason,
		Status:      "pending",
		Drafts:      append([]Draft{}, task.Drafts...),
		Attachments: append([]Attachment{}, task.Attachments...),
		Approvals:   append([]ApprovalAction{}, task.Approvals...),
		Snapshot: ContextSnapshot{
			TakenAt:     now,
			Goals:       append([]Goal{}, task.Goals...),
			MemoryRefs:  append([]MemoryRef{}, task.MemoryRefs...),
			Checkpoints: append([]Checkpoint{}, task.Checkpoints...),
		},
		Lease:      lease,
		Unfinished: task.UnfinishedItems(),
		Attempt:    1,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
}

// deliver attempts transport delivery and records the outcome on the package.
func (s *Service) deliver(ctx context.Context, pkg *HandoffPackage) {
	now := s.clock.Now()
	if err := s.transport.Deliver(ctx, pkg); err != nil {
		pkg.Status = "failed"
		pkg.LastError = err.Error()
		pkg.UpdatedAt = now
		_, _ = s.store.AppendEvent(ctx, Event{
			Time:      now,
			TaskID:    pkg.TaskID,
			HandoffID: pkg.ID,
			Actor:     pkg.From,
			Type:      EvHandoffFailed,
			Detail:    map[string]any{"attempt": pkg.Attempt, "error": err.Error()},
		})
		return
	}
	pkg.Status = "delivered"
	pkg.LastError = ""
	pkg.DeliveredAt = &now
	pkg.UpdatedAt = now
	_, _ = s.store.AppendEvent(ctx, Event{
		Time:      now,
		TaskID:    pkg.TaskID,
		HandoffID: pkg.ID,
		Actor:     pkg.From,
		Type:      EvHandoffDelivered,
		Detail:    map[string]any{"attempt": pkg.Attempt},
	})
}

// RetryHandoff re-attempts delivery of a failed package, incrementing the
// attempt counter and refreshing the lease window.
func (s *Service) RetryHandoff(ctx context.Context, handoffID string, actor Executor) (*HandoffPackage, error) {
	pkg, err := s.store.GetHandoff(ctx, handoffID)
	if err != nil {
		return nil, err
	}
	if pkg.Status != "failed" {
		return nil, newError(CodeHandoffNotActive,
			"only failed packages can be retried, current status: "+pkg.Status)
	}
	task, err := s.store.GetTask(ctx, pkg.TaskID)
	if err != nil {
		return nil, err
	}
	if task.Owner.ID != actor.ID || task.Owner.Session != actor.Session {
		return nil, s.reject(ctx, task, actor, "only the original owner can retry delivery")
	}
	now := s.clock.Now()
	pkg.Attempt++
	pkg.Lease.GrantedAt = now
	pkg.Lease.ExpiresAt = now.Add(s.leaseTTL)
	pkg.Lease.RenewedAt = now
	pkg.UpdatedAt = now
	if err := s.store.SaveHandoff(ctx, pkg); err != nil {
		return nil, err
	}
	task.ActiveLease = &pkg.Lease
	if err := s.store.SaveTask(ctx, task); err != nil {
		return nil, err
	}
	_, _ = s.store.AppendEvent(ctx, Event{
		Time:      now,
		TaskID:    task.ID,
		HandoffID: pkg.ID,
		Actor:     actor,
		Type:      EvHandoffRetried,
		Detail:    map[string]any{"attempt": pkg.Attempt},
	})
	s.deliver(ctx, pkg)
	if err := s.store.SaveHandoff(ctx, pkg); err != nil {
		return nil, err
	}
	return pkg, nil
}
