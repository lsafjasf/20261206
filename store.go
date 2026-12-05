package main

import (
	"errors"
	"fmt"
	"sync"
	"time"
)

const (
	highScoreCut = 0.8
	lowScoreCut  = 0.4
)

// store keeps all state in memory; JSON snapshots are the durable output.
type store struct {
	mu         sync.Mutex
	samples    []Sample
	thresholds map[string][]ThresholdSnapshot // key: task+"\x00"+version
	decisions  []Decision
	review     []ReviewItem
	nextID     int
}

func newStore() *store {
	return &store{thresholds: make(map[string][]ThresholdSnapshot)}
}

func keyOf(task, version string) string { return task + "\x00" + version }

func (s *store) genID(prefix string) string {
	s.nextID++
	return fmt.Sprintf("%s-%06d", prefix, s.nextID)
}

// addSample records a feedback sample and flags confidence/accuracy
// anomalies for human review.
func (s *store) addSample(sm Sample) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if sm.At.IsZero() {
		sm.At = time.Now().UTC()
	}
	s.samples = append(s.samples, sm)
	cal := buildCalibration(sm.Task, sm.Version, s.samples)
	kinds := anomalyKinds(cal, sm, highScoreCut, lowScoreCut)
	for _, kind := range kinds {
		s.review = append(s.review, ReviewItem{
			ID:        s.genID("rev"),
			Kind:      kind,
			Task:      sm.Task,
			Version:   sm.Version,
			Detail:    fmt.Sprintf("confidence=%.2f correct=%t source=%s", sm.Confidence, sm.Correct, sm.Source),
			Open:      true,
			CreatedAt: sm.At,
		})
	}
	return kinds
}

// setThreshold appends a new immutable threshold snapshot. Historical
// decisions keep referencing the snapshot ID they were made with.
func (s *store) setThreshold(ts ThresholdSnapshot) ThresholdSnapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	ts.ID = s.genID("thr")
	ts.CreatedAt = time.Now().UTC()
	k := keyOf(ts.Task, ts.Version)
	s.thresholds[k] = append(s.thresholds[k], ts)
	return ts
}

// currentThreshold returns the latest snapshot, or a default when none
// has been configured yet.
func (s *store) currentThreshold(task, version string) ThresholdSnapshot {
	list := s.thresholds[keyOf(task, version)]
	if len(list) == 0 {
		return ThresholdSnapshot{
			ID:               "thr-default",
			Task:             task,
			Version:          version,
			PassThreshold:    0.8,
			MinSamples:       30,
			InsufficientMode: DecisionEscalate,
		}
	}
	return list[len(list)-1]
}

var errInsufficientSamples = errors.New("insufficient samples")

// evaluate applies the calibrated gate to one query result.
func (s *store) evaluate(req QueryRequest, answer string, confidence float64) Decision {
	s.mu.Lock()
	defer s.mu.Unlock()
	thr := s.currentThreshold(req.Task, req.Version)
	cal := buildCalibration(req.Task, req.Version, s.samples)
	d := Decision{
		ID:                s.genID("dec"),
		Task:              req.Task,
		Version:           req.Version,
		Query:             req.Query,
		Answer:            answer,
		Confidence:        confidence,
		Sources:           req.Sources,
		ThresholdSnapshot: thr.ID,
		SampleCount:       cal.Total,
		At:                time.Now().UTC(),
	}
	lo, hi, _, ok := cal.intervalFor(confidence)
	switch {
	case cal.Total < thr.MinSamples || !ok:
		// Not enough evidence: only refuse or escalate, never guess.
		if thr.InsufficientMode == DecisionRefuse {
			d.Outcome = DecisionRefuse
		} else {
			d.Outcome = DecisionEscalate
		}
		s.review = append(s.review, ReviewItem{
			ID:        s.genID("rev"),
			Kind:      "insufficient_samples",
			Task:      req.Task,
			Version:   req.Version,
			Query:     req.Query,
			Detail:    fmt.Sprintf("samples=%d min=%d", cal.Total, thr.MinSamples),
			Open:      true,
			CreatedAt: d.At,
		})
	case lo >= thr.PassThreshold:
		d.Outcome = DecisionPass
		d.CalibratedLower, d.CalibratedUpper = lo, hi
	case hi < thr.PassThreshold:
		d.Outcome = DecisionReject
		d.CalibratedLower, d.CalibratedUpper = lo, hi
	default:
		d.Outcome = DecisionReview
		d.CalibratedLower, d.CalibratedUpper = lo, hi
	}
	s.decisions = append(s.decisions, d)
	return d
}
