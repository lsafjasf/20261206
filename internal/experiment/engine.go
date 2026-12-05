package experiment

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"abquality/internal/mock"
	"abquality/internal/stats"
)

// Downstream is the local mock boundary the engine depends on.
type Downstream interface {
	Invoke(call mock.Call) (mock.Result, error)
}

// Repository is the persistence boundary.
type Repository interface {
	Create(st *ExperimentState) error
	Load(id string) (*ExperimentState, error)
	Save(st *ExperimentState) error
	List() ([]string, error)
	AppendIngest(st *ExperimentState, obs Observation, fail *FailureRecord) error
}

// Engine orchestrates experiments against a local mock and JSON store.
type Engine struct {
	repo Repository
	mock Downstream
	now  func() time.Time
}

func NewEngine(repo Repository, downstream Downstream) *Engine {
	return &Engine{
		repo: repo,
		mock: downstream,
		now:  func() time.Time { return time.Now().UTC() },
	}
}

func newID(prefix string) string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return prefix + "_" + hex.EncodeToString(b[:])
}

// Create validates the spec, computes fixed per-metric sample sizes and
// persists the initial running state with epoch 1.
func (e *Engine) Create(spec ExperimentSpec) (*ExperimentState, error) {
	if spec.ID == "" {
		return nil, errors.New("spec.id is required")
	}
	if spec.ModelVersion == "" || spec.ConfigVersion == "" || spec.SampleVersion == "" {
		return nil, errors.New("modelVersion, configVersion and sampleVersion are required")
	}
	if len(spec.Metrics) == 0 {
		return nil, errors.New("at least one metric is required")
	}
	if spec.AnomalyRateLimit <= 0 {
		spec.AnomalyRateLimit = 0.1
	}
	for i := range spec.Metrics {
		m := &spec.Metrics[i]
		if m.Name == "" {
			return nil, errors.New("metric name is required")
		}
		if m.Alpha <= 0 || m.Alpha >= 1 || m.Beta <= 0 || m.Beta >= 1 {
			return nil, fmt.Errorf("metric %q has invalid alpha/beta", m.Name)
		}
		if m.MDE <= 0 {
			return nil, fmt.Errorf("metric %q requires a positive MDE", m.Name)
		}
		var varianceSum float64
		if m.Type.Binary() {
			varianceSum = 0.5 // worst case p(1-p)=0.25 per group, two groups
		} else {
			if m.SigmaSD <= 0 {
				return nil, fmt.Errorf("metric %q requires sigmaSd", m.Name)
			}
			varianceSum = 2 * m.SigmaSD * m.SigmaSD
		}
		m.RequiredPerGroup = stats.SampleSize(m.Alpha, m.Beta, m.MDE, varianceSum)
	}
	spec.CreatedAt = e.now()
	st := &ExperimentState{
		Spec:   spec,
		Epoch:  1,
		Status: StatusRunning,
		Current: &AssignmentDoc{
			ExperimentID: spec.ID,
			Epoch:        1,
			Groups:       map[string]Group{},
			CreatedAt:    e.now(),
		},
	}
	if err := e.repo.Create(st); err != nil {
		return nil, err
	}
	return st, nil
}

// Get loads an experiment.
func (e *Engine) Get(id string) (*ExperimentState, error) { return e.repo.Load(id) }

// List returns all experiment IDs.
func (e *Engine) List() ([]string, error) { return e.repo.List() }

// recordFailure appends an auditable failure record.
func (e *Engine) recordFailure(st *ExperimentState, caller, subject, stage string, err error) {
	st.Failures = append(st.Failures, FailureRecord{
		ID:           newID("fail"),
		ExperimentID: st.Spec.ID,
		Epoch:        st.Epoch,
		Caller:       caller,
		SubjectID:    subject,
		Stage:        stage,
		Reason:       err.Error(),
		At:           e.now(),
	})
}
