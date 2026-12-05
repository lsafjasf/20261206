package handoff

import "context"

// AcceptHandoff is called by the receiver. It is idempotent: a repeated call
// by the same receiver returns the already-accepted package without changing
// state, while a wrong receiver or expired lease is rejected.
func (s *Service) AcceptHandoff(ctx context.Context, handoffID string, receiver Executor) (*HandoffPackage, error) {
	pkg, err := s.store.GetHandoff(ctx, handoffID)
	if err != nil {
		return nil, err
	}
	if pkg.To.ID != receiver.ID || pkg.To.Session != receiver.Session {
		return nil, newError(CodeWrongReceiver,
			"package is addressed to another executor")
	}
	// Idempotent duplicate receive: replay the settled outcome.
	if pkg.Status == "accepted" {
		_, _ = s.store.AppendEvent(ctx, Event{
			Time:      s.clock.Now(),
			TaskID:    pkg.TaskID,
			HandoffID: pkg.ID,
			Actor:     receiver,
			Type:      EvHandoffAccepted,
			Detail:    map[string]any{"idempotent": true},
		})
		return pkg, nil
	}
	if pkg.Status == "rejected" {
		return nil, newError(CodeHandoffNotActive,
			"package was already rejected: "+pkg.RejectReason)
	}
	if pkg.Status != "delivered" {
		return nil, newError(CodeDeliveryFailed,
			"package has not been delivered, current status: "+pkg.Status)
	}
	now := s.clock.Now()
	if !pkg.Lease.Valid(receiver, now) {
		return nil, newError(CodeLeaseExpired, "lease expired before acceptance")
	}

	pkg.Status = "accepted"
	pkg.AcceptedAt = &now
	pkg.UpdatedAt = now
	if err := s.store.SaveHandoff(ctx, pkg); err != nil {
		return nil, err
	}

	task, err := s.store.GetTask(ctx, pkg.TaskID)
	if err != nil {
		return nil, err
	}
	task.State = StateHandoffDone
	task.Owner = receiver
	task.ActiveLease = &pkg.Lease
	task.ActiveHandoff = ""
	task.UpdatedAt = now
	if err := s.store.SaveTask(ctx, task); err != nil {
		return nil, err
	}
	_, err = s.store.AppendEvent(ctx, Event{
		Time:      now,
		TaskID:    task.ID,
		HandoffID: pkg.ID,
		Actor:     receiver,
		Type:      EvHandoffAccepted,
		Detail:    map[string]any{"idempotent": false},
	})
	if err != nil {
		return nil, err
	}
	return pkg, nil
}

// RejectHandoff lets the named receiver decline a delivered package.
func (s *Service) RejectHandoff(ctx context.Context, handoffID string, receiver Executor, reason string) (*HandoffPackage, error) {
	pkg, err := s.store.GetHandoff(ctx, handoffID)
	if err != nil {
		return nil, err
	}
	if pkg.To.ID != receiver.ID || pkg.To.Session != receiver.Session {
		return nil, newError(CodeWrongReceiver, "package is addressed to another executor")
	}
	if pkg.Status != "delivered" {
		return nil, newError(CodeHandoffNotActive,
			"only delivered packages can be rejected, current status: "+pkg.Status)
	}
	now := s.clock.Now()
	pkg.Status = "rejected"
	pkg.RejectReason = reason
	pkg.UpdatedAt = now
	if err := s.store.SaveHandoff(ctx, pkg); err != nil {
		return nil, err
	}
	task, err := s.store.GetTask(ctx, pkg.TaskID)
	if err != nil {
		return nil, err
	}
	// Rejection returns write authority to the original owner.
	task.State = StateActive
	task.ActiveLease = nil
	task.ActiveHandoff = ""
	task.UpdatedAt = now
	if err := s.store.SaveTask(ctx, task); err != nil {
		return nil, err
	}
	_, err = s.store.AppendEvent(ctx, Event{
		Time:      now,
		TaskID:    task.ID,
		HandoffID: pkg.ID,
		Actor:     receiver,
		Type:      EvHandoffRejected,
		Detail:    map[string]any{"reason": reason},
	})
	return pkg, err
}

// RenewLease extends the receiver's lease while a handoff is still active.
func (s *Service) RenewLease(ctx context.Context, handoffID string, receiver Executor) (*Lease, error) {
	pkg, err := s.store.GetHandoff(ctx, handoffID)
	if err != nil {
		return nil, err
	}
	if pkg.To.ID != receiver.ID || pkg.To.Session != receiver.Session {
		return nil, newError(CodeWrongReceiver, "package is addressed to another executor")
	}
	if pkg.Status != "delivered" && pkg.Status != "accepted" {
		return nil, newError(CodeHandoffNotActive,
			"cannot renew lease in status: "+pkg.Status)
	}
	now := s.clock.Now()
	pkg.Lease.RenewedAt = now
	pkg.Lease.ExpiresAt = now.Add(s.leaseTTL)
	pkg.UpdatedAt = now
	if err := s.store.SaveHandoff(ctx, pkg); err != nil {
		return nil, err
	}
	task, err := s.store.GetTask(ctx, pkg.TaskID)
	if err != nil {
		return nil, err
	}
	task.ActiveLease = &pkg.Lease
	task.UpdatedAt = now
	if err := s.store.SaveTask(ctx, task); err != nil {
		return nil, err
	}
	_, err = s.store.AppendEvent(ctx, Event{
		Time:      now,
		TaskID:    task.ID,
		HandoffID: pkg.ID,
		Actor:     receiver,
		Type:      EvLeaseRenewed,
		Detail:    map[string]any{"expiresAt": pkg.Lease.ExpiresAt},
	})
	return &pkg.Lease, err
}
