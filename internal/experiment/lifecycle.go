package experiment

// Rollback retires the current epoch's buckets and opens a fresh epoch.
// Retired assignment documents are retained on disk but can never serve a
// lookup again: subjects must be re-bucketed under the new epoch salt.
func (e *Engine) Rollback(id, detail string) (*ExperimentState, error) {
	st, err := e.repo.Load(id)
	if err != nil {
		return nil, err
	}
	if st.Current != nil {
		now := e.now()
		retired := *st.Current
		retired.RetiredAt = &now
		retired.RetiredReason = StopRollback
		st.Retired = append(st.Retired, retired)
	}
	st.Epoch++
	st.Status = StatusRunning
	st.Current = &AssignmentDoc{
		ExperimentID: st.Spec.ID,
		Epoch:        st.Epoch,
		Groups:       map[string]Group{},
		CreatedAt:    e.now(),
	}
	st.StopHistory = append(st.StopHistory, StopDoc{
		ExperimentID: st.Spec.ID,
		Epoch:        st.Epoch - 1,
		Reason:       StopRollback,
		At:           e.now(),
		Detail:       detail,
	})
	st.UpdatedAt = e.now()
	if err := e.repo.Save(st); err != nil {
		return nil, err
	}
	return st, nil
}

// Stop manually halts a running experiment and records the reason.
func (e *Engine) Stop(id, detail string) (*ExperimentState, error) {
	st, err := e.repo.Load(id)
	if err != nil {
		return nil, err
	}
	if st.Status != StatusRunning {
		return nil, ErrExperimentStopped
	}
	e.stopLocked(st, StopManual, detail, "")
	if err := e.repo.Save(st); err != nil {
		return nil, err
	}
	return st, nil
}

// Receipts returns all stored receipts for an experiment.
func (e *Engine) Receipts(id string) ([]Receipt, error) {
	st, err := e.repo.Load(id)
	if err != nil {
		return nil, err
	}
	return st.Receipts, nil
}

// Failures returns all stored failure records for an experiment.
func (e *Engine) Failures(id string) ([]FailureRecord, error) {
	st, err := e.repo.Load(id)
	if err != nil {
		return nil, err
	}
	return st.Failures, nil
}
