package handoff

import "context"

// authorizeWrite enforces single-writer semantics:
//   - active tasks accept only the current owner;
//   - while a handoff is in flight the old owner is rejected and only the
//     lease holder (receiver) may write, and only before lease expiry.
func (s *Service) authorizeWrite(ctx context.Context, task *Task, actor Executor) error {
	now := s.clock.Now()
	switch task.State {
	case StateActive:
		if actor.ID == task.Owner.ID && actor.Session == task.Owner.Session {
			return nil
		}
		return s.reject(ctx, task, actor, "actor is not the active owner")
	case StateHandingOff:
		// The previous executor loses write authority immediately.
		if actor.ID == task.Owner.ID && actor.Session == task.Owner.Session {
			return s.reject(ctx, task, actor,
				"old executor write rejected after handoff initiation")
		}
		if task.ActiveLease == nil {
			return newError(CodeLeaseExpired, "no active lease on task")
		}
		if !task.ActiveLease.Valid(actor, now) {
			if now.After(task.ActiveLease.ExpiresAt) {
				return newError(CodeLeaseExpired, "lease expired at "+
					task.ActiveLease.ExpiresAt.Format("2006-01-02T15:04:05Z07:00"))
			}
			return s.reject(ctx, task, actor, "actor is not the lease holder")
		}
		return nil
	case StateHandoffDone:
		// Ownership has transferred: only the lease holder may write.
		if task.ActiveLease == nil {
			return newError(CodeLeaseExpired, "no active lease on task")
		}
		if !task.ActiveLease.Valid(actor, now) {
			if now.After(task.ActiveLease.ExpiresAt) {
				return newError(CodeLeaseExpired, "lease expired at "+
					task.ActiveLease.ExpiresAt.Format("2006-01-02T15:04:05Z07:00"))
			}
			return s.reject(ctx, task, actor, "actor is not the lease holder")
		}
		return nil
	default:
		return s.reject(ctx, task, actor, "task is not writable in state "+task.State)
	}
}

func (s *Service) reject(ctx context.Context, task *Task, actor Executor, reason string) error {
	_, _ = s.store.AppendEvent(ctx, Event{
		Time:   s.clock.Now(),
		TaskID: task.ID,
		Actor:  actor,
		Type:   EvWriteRejected,
		Detail: map[string]any{"reason": reason, "state": task.State},
	})
	return newError(CodeStaleExecutor, reason)
}

// UpdateDraftInput mutates one draft, provided the actor still holds write rights.
type UpdateDraftInput struct {
	TaskID  string
	Actor   Executor
	DraftID string
	Title   string
	Content string
}

// UpdateDraft rewrites a draft under single-writer protection.
func (s *Service) UpdateDraft(ctx context.Context, in UpdateDraftInput) (*Task, error) {
	task, err := s.store.GetTask(ctx, in.TaskID)
	if err != nil {
		return nil, err
	}
	if err := s.authorizeWrite(ctx, task, in.Actor); err != nil {
		return nil, err
	}
	idx := task.draftIndex(in.DraftID)
	if idx < 0 {
		return nil, newError(CodeNotFound, "draft "+in.DraftID+" not found")
	}
	task.Drafts[idx].Title = in.Title
	task.Drafts[idx].Content = in.Content
	task.Drafts[idx].Updated = s.clock.Now()
	task.UpdatedAt = s.clock.Now()
	if err := s.store.SaveTask(ctx, task); err != nil {
		return nil, err
	}
	return task, nil
}

// AddAttachment migrates a new attachment through the same write gate.
func (s *Service) AddAttachment(ctx context.Context, taskID string, actor Executor, att Attachment) (*Task, error) {
	task, err := s.store.GetTask(ctx, taskID)
	if err != nil {
		return nil, err
	}
	if err := s.authorizeWrite(ctx, task, actor); err != nil {
		return nil, err
	}
	if att.ID == "" || att.URI == "" {
		return nil, newError(CodeInvalidInput, "attachment id and uri are required")
	}
	task.Attachments = append(task.Attachments, att)
	task.UpdatedAt = s.clock.Now()
	if err := s.store.SaveTask(ctx, task); err != nil {
		return nil, err
	}
	return task, nil
}

// DecideApproval resolves a pending approval through the same write gate.
func (s *Service) DecideApproval(ctx context.Context, taskID string, actor Executor, approvalID, status string) (*Task, error) {
	if status != "approved" && status != "rejected" {
		return nil, newError(CodeInvalidInput, "status must be approved or rejected")
	}
	task, err := s.store.GetTask(ctx, taskID)
	if err != nil {
		return nil, err
	}
	if err := s.authorizeWrite(ctx, task, actor); err != nil {
		return nil, err
	}
	for i := range task.Approvals {
		if task.Approvals[i].ID == approvalID {
			task.Approvals[i].Status = status
			task.UpdatedAt = s.clock.Now()
			return task, s.store.SaveTask(ctx, task)
		}
	}
	return nil, newError(CodeNotFound, "approval "+approvalID+" not found")
}
