package prov

import "fmt"

// StartOperation creates a resumable operation over n work items.
func (s *Service) StartOperation(kind string, total int) (Operation, error) {
	s.st.mu.Lock()
	defer s.st.mu.Unlock()
	op := Operation{ID: s.st.nextID("op"), Kind: kind, Total: total, Status: "pending"}
	s.st.Operations[op.ID] = op
	return op, s.st.save()
}

// Resume advances an operation by up to step items, persisting a checkpoint
// after each call so an interrupted run can continue where it stopped.
func (s *Service) Resume(opID string, step int) (Operation, error) {
	s.st.mu.Lock()
	defer s.st.mu.Unlock()
	op, ok := s.st.Operations[opID]
	if !ok {
		return Operation{}, fmt.Errorf("unknown operation %s", opID)
	}
	if op.Status == "completed" {
		return op, nil
	}
	if step <= 0 {
		step = 1
	}
	op.Status = "running"
	op.Done += step
	if op.Done >= op.Total {
		op.Done = op.Total
		op.Status = "completed"
		op.Checkpoint = ""
	} else {
		op.Checkpoint = fmt.Sprintf("offset:%d", op.Done)
	}
	s.st.Operations[op.ID] = op
	return op, s.st.save()
}

// Pause marks a running operation as resumable later.
func (s *Service) Pause(opID string) (Operation, error) {
	s.st.mu.Lock()
	defer s.st.mu.Unlock()
	op, ok := s.st.Operations[opID]
	if !ok {
		return Operation{}, fmt.Errorf("unknown operation %s", opID)
	}
	if op.Status == "running" || op.Status == "pending" {
		op.Status = "paused"
		s.st.Operations[op.ID] = op
	}
	return op, s.st.save()
}
