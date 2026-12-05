package experiment

import (
	"errors"

	"abquality/internal/mock"
)

// IngestRequest carries one call to process through the local mock.
type IngestRequest struct {
	SubjectID string
	Caller    string
	Scenario  string
}

// IngestResult reports what happened to a single processed call.
type IngestResult struct {
	Observation *Observation
	Failure     *FailureRecord
	Stopped     bool
	StopReason  StopReason
}

var ErrInvalidCall = errors.New("invalid ingest request")

// Ingest assigns the subject to its deterministic bucket in the current
// epoch, calls the local mock, and retains the observation (or a failure
// record including the caller and processing status).
func (e *Engine) Ingest(id string, req IngestRequest) (IngestResult, error) {
	if req.SubjectID == "" || req.Caller == "" || req.Scenario == "" {
		return IngestResult{}, ErrInvalidCall
	}
	st, err := e.repo.Load(id)
	if err != nil {
		return IngestResult{}, err
	}
	if st.Status != StatusRunning {
		e.recordFailure(st, req.Caller, req.SubjectID, "ingest", ErrExperimentStopped)
		f := st.Failures[len(st.Failures)-1]
		_ = e.repo.AppendIngest(st, Observation{}, &f)
		return IngestResult{Failure: &st.Failures[len(st.Failures)-1]}, ErrExperimentStopped
	}

	group := st.ensureAssignment(req.SubjectID)
	res, err := e.mock.Invoke(mock.Call{
		ExperimentID: id,
		SubjectID:    req.SubjectID,
		Caller:       req.Caller,
		Scenario:     req.Scenario,
		Group:        string(group),
	})
	if err != nil {
		e.recordFailure(st, req.Caller, req.SubjectID, "mock_invoke", err)
		f := st.Failures[len(st.Failures)-1]
		if saveErr := e.repo.AppendIngest(st, Observation{}, &f); saveErr != nil {
			return IngestResult{}, saveErr
		}
		return IngestResult{Failure: &f}, nil
	}

	obs := Observation{
		ExperimentID: id,
		Epoch:        st.Epoch,
		SubjectID:    req.SubjectID,
		Group:        group,
		Scenario:     req.Scenario,
		Caller:       req.Caller,
		Status:       res.Status,
		LatencyMS:    res.LatencyMS,
		IsError:      res.IsError,
		IsSuccess:    res.IsSuccess,
		Anomaly:      res.Anomaly,
		AnomalyNote:  res.Note,
		At:           res.At,
	}
	st.Observations = append(st.Observations, obs)
	st.UpdatedAt = e.now()

	out := IngestResult{Observation: &obs}
	// Hard guard: an excessive anomaly rate stops the experiment immediately.
	// Require a minimum window so a single early fluctuation cannot stop it.
	const minAnomalyWindow = 100
	currentCount := 0
	for _, o := range st.Observations {
		if o.Epoch == st.Epoch {
			currentCount++
		}
	}
	if currentCount >= minAnomalyWindow {
		if rate := anomalyRate(st); rate > st.Spec.AnomalyRateLimit {
			e.stopLocked(st, StopAnomalyGuard, "anomaly rate exceeded hard limit", "")
			out.Stopped = true
			out.StopReason = StopAnomalyGuard
		}
	}
	if err := e.repo.AppendIngest(st, obs, nil); err != nil {
		return IngestResult{}, err
	}
	if out.Stopped {
		if err := e.repo.Save(st); err != nil {
			return IngestResult{}, err
		}
	}
	return out, nil
}

func anomalyRate(st *ExperimentState) float64 {
	total, anomalies := 0, 0
	for _, o := range st.Observations {
		if o.Epoch != st.Epoch {
			continue
		}
		total++
		if o.Anomaly {
			anomalies++
		}
	}
	if total == 0 {
		return 0
	}
	return float64(anomalies) / float64(total)
}

func (e *Engine) stopLocked(st *ExperimentState, reason StopReason, detail, receiptID string) {
	st.Status = StatusStopped
	doc := StopDoc{
		ExperimentID: st.Spec.ID,
		Epoch:        st.Epoch,
		Reason:       reason,
		At:           e.now(),
		Detail:       detail,
		ReceiptID:    receiptID,
	}
	st.StopHistory = append(st.StopHistory, doc)
	st.UpdatedAt = e.now()
}
