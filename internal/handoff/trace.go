package handoff

import "context"

// ReceiverPermission describes what a given receiver may currently do.
type ReceiverPermission struct {
	Executor       Executor `json:"executor"`
	CanWrite       bool     `json:"canWrite"`
	CanAccept      bool     `json:"canAccept"`
	CanRenewLease  bool     `json:"canRenewLease"`
	LeaseToken     string   `json:"leaseToken,omitempty"`
	LeaseExpiresAt string   `json:"leaseExpiresAt,omitempty"`
	LeaseValid     bool     `json:"leaseValid"`
	Reason         string   `json:"reason,omitempty"`
}

// TraceView is the traceable read model for a task.
type TraceView struct {
	Task        *Task               `json:"task"`
	Handoffs    []*HandoffPackage   `json:"handoffs"`
	Unfinished  []string            `json:"unfinished"`
	Permissions *ReceiverPermission `json:"permissions,omitempty"`
	Events      []Event             `json:"events"`
}

// Trace builds the full audit view; when receiver is non-nil it also derives
// that executor's current permissions and lease status.
func (s *Service) Trace(ctx context.Context, taskID string, receiver *Executor) (*TraceView, error) {
	task, err := s.store.GetTask(ctx, taskID)
	if err != nil {
		return nil, err
	}
	handoffs, err := s.store.ListHandoffs(ctx, taskID)
	if err != nil {
		return nil, err
	}
	events, err := s.store.Events(ctx, taskID)
	if err != nil {
		return nil, err
	}
	view := &TraceView{
		Task:       task,
		Handoffs:   handoffs,
		Unfinished: task.UnfinishedItems(),
		Events:     events,
	}
	if receiver != nil {
		view.Permissions = s.permissions(task, receiver)
	}
	return view, nil
}

func (s *Service) permissions(task *Task, receiver *Executor) *ReceiverPermission {
	now := s.clock.Now()
	p := &ReceiverPermission{Executor: *receiver}
	if task.ActiveLease != nil {
		p.LeaseToken = task.ActiveLease.Token
		p.LeaseExpiresAt = task.ActiveLease.ExpiresAt.Format(layout)
		p.LeaseValid = task.ActiveLease.Valid(*receiver, now)
	}
	addressed := task.ActiveLease != nil &&
		task.ActiveLease.Receiver.ID == receiver.ID &&
		task.ActiveLease.Receiver.Session == receiver.Session

	switch task.State {
	case StateHandingOff:
		p.CanAccept = addressed && p.LeaseValid
		p.CanRenewLease = addressed
		p.CanWrite = false
		if !addressed {
			p.Reason = "executor is not the addressed receiver"
		} else if !p.LeaseValid {
			p.Reason = "lease has expired"
		}
	case StateHandoffDone:
		p.CanWrite = addressed && p.LeaseValid
		p.CanRenewLease = addressed && p.LeaseValid
		if !p.CanWrite {
			p.Reason = "write requires a valid lease"
		}
	case StateActive:
		p.Reason = "task has no active handoff"
	default:
		p.Reason = "task is " + task.State
	}
	return p
}

// GetHandoff exposes a single package for transport handlers.
func (s *Service) GetHandoff(ctx context.Context, id string) (*HandoffPackage, error) {
	return s.store.GetHandoff(ctx, id)
}

// GetTask exposes a single task snapshot.
func (s *Service) GetTask(ctx context.Context, id string) (*Task, error) {
	return s.store.GetTask(ctx, id)
}
