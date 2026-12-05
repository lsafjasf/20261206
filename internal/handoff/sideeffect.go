package handoff

import "context"

// SideEffectResult is returned to callers and flags replayed executions.
type SideEffectResult struct {
	Key       string `json:"key"`
	Result    string `json:"result"`
	Replayed  bool   `json:"replayed"`
	StartedAt string `json:"startedAt"`
	EndedAt   string `json:"endedAt"`
}

// ExecuteSideEffect runs a registered handler once per key. Concurrent calls
// for the same key are blocked at the service boundary (the second session
// receives side_effect_in_flight instead of executing), and completed effects
// are replayed idempotently from the task snapshot.
func (s *Service) ExecuteSideEffect(ctx context.Context, taskID, kind, key string, actor Executor) (*SideEffectResult, error) {
	if key == "" || kind == "" {
		return nil, newError(CodeInvalidInput, "kind and key are required")
	}
	task, err := s.store.GetTask(ctx, taskID)
	if err != nil {
		return nil, err
	}
	if err := s.authorizeWrite(ctx, task, actor); err != nil {
		return nil, err
	}

	s.mu.Lock()
	handler, ok := s.handlers[kind]
	if !ok {
		s.mu.Unlock()
		return nil, newError(CodeInvalidInput, "no handler registered for kind "+kind)
	}
	// Already completed: replay without invoking the handler again.
	if idx := task.sideEffectIndex(key); idx >= 0 {
		run := task.SideEffects[idx]
		s.mu.Unlock()
		_, _ = s.store.AppendEvent(ctx, Event{
			Time:   s.clock.Now(),
			TaskID: taskID,
			Actor:  actor,
			Type:   EvSideEffectReplayed,
			Detail: map[string]any{"kind": kind, "key": key},
		})
		return &SideEffectResult{
			Key:       run.Key,
			Result:    run.Result,
			Replayed:  true,
			StartedAt: run.StartedAt.Format(layout),
			EndedAt:   run.EndedAt.Format(layout),
		}, nil
	}
	// In-flight from another session: refuse instead of double-executing.
	if _, busy := s.inFlight[key]; busy {
		s.mu.Unlock()
		_, _ = s.store.AppendEvent(ctx, Event{
			Time:   s.clock.Now(),
			TaskID: taskID,
			Actor:  actor,
			Type:   EvSideEffectBlocked,
			Detail: map[string]any{"kind": kind, "key": key},
		})
		return nil, newError(CodeSideEffectInFlight,
			"side effect "+key+" is already executing in another session")
	}
	s.inFlight[key] = struct{}{}
	s.mu.Unlock()

	started := s.clock.Now()
	_, _ = s.store.AppendEvent(ctx, Event{
		Time:   started,
		TaskID: taskID,
		Actor:  actor,
		Type:   EvSideEffectStarted,
		Detail: map[string]any{"kind": kind, "key": key},
	})

	result, handlerErr := handler(ctx, key)

	s.mu.Lock()
	delete(s.inFlight, key)
	s.mu.Unlock()

	ended := s.clock.Now()
	if handlerErr != nil {
		return nil, handlerErr
	}

	// Persist the run so restarts and duplicates replay the same outcome.
	task, err = s.store.GetTask(ctx, taskID)
	if err != nil {
		return nil, err
	}
	run := SideEffectRun{
		Key:       key,
		Executor:  actor,
		Result:    result,
		StartedAt: started,
		EndedAt:   ended,
	}
	task.SideEffects = append(task.SideEffects, run)
	task.UpdatedAt = ended
	if err := s.store.SaveTask(ctx, task); err != nil {
		return nil, err
	}
	_, _ = s.store.AppendEvent(ctx, Event{
		Time:   ended,
		TaskID: taskID,
		Actor:  actor,
		Type:   EvSideEffectDone,
		Detail: map[string]any{"kind": kind, "key": key},
	})
	return &SideEffectResult{
		Key:       key,
		Result:    result,
		Replayed:  false,
		StartedAt: started.Format(layout),
		EndedAt:   ended.Format(layout),
	}, nil
}

const layout = "2006-01-02T15:04:05.000000000Z07:00"
