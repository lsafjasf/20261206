// Package mock is a local, deterministic stand-in for the downstream service
// that an experiment would normally call. It emits latency and anomaly
// fluctuations without any network access and preserves the caller identity
// and processing status on every record.
package mock

import (
	"errors"
	"math/rand/v2"
	"time"
)

// Call is one unit of work handed to the mock downstream.
type Call struct {
	ExperimentID string
	SubjectID    string
	Caller       string
	Scenario     string
	Group        string
}

// Result is the mock's response. Failed calls surface ErrFlaky so the engine
// can keep a failure record instead of dropping the event.
type Result struct {
	LatencyMS float64
	IsError   bool
	IsSuccess bool
	Anomaly   bool
	Note      string
	Status    string
	At        time.Time
}

// ErrFlaky marks a simulated downstream failure (timeout/5xx).
var ErrFlaky = errors.New("mock: simulated downstream failure")

// scenarioProfile defines per-scenario baseline behavior.
type scenarioProfile struct {
	baseLatency float64
	jitter      float64
	errorRate   float64
}

// Source is safe for concurrent use because every call uses its own RNG
// derived from a fixed seed plus call coordinates, keeping output reproducible.
type Source struct {
	seed     [32]byte
	now      func() time.Time
	profiles map[string]scenarioProfile
	// failureRate injects hard processing failures that become failure records.
	failureRate float64
}

// Option customizes a Source while keeping it purely local.
type Option func(*Source)

func WithFailureRate(rate float64) Option {
	return func(s *Source) { s.failureRate = rate }
}

// NewSource builds a mock source for the given scenarios and fixed seed text.
func NewSource(seedText string, failureRate float64) *Source {
	s := &Source{failureRate: failureRate}
	copy(s.seed[:], padSeed(seedText))
	s.now = func() time.Time { return time.Now().UTC() }
	s.profiles = map[string]scenarioProfile{
		"homepage": {baseLatency: 80, jitter: 18, errorRate: 0.01},
		"search":   {baseLatency: 140, jitter: 35, errorRate: 0.02},
		"checkout": {baseLatency: 220, jitter: 55, errorRate: 0.03},
	}
	return s
}

func padSeed(text string) []byte {
	out := make([]byte, 32)
	copy(out, text)
	return out
}

// derivedRNG gives a deterministic stream per (experiment, subject, scenario).
func (s *Source) derivedRNG(c Call, salt uint64) *rand.Rand {
	key := fnvString(c.ExperimentID + "|" + c.SubjectID + "|" + c.Scenario)
	pcg := rand.NewPCG(key^s.seedWord0()^salt, key^s.seedWord1()^(salt<<1|1))
	return rand.New(pcg)
}

func (s *Source) seedWord0() uint64 { return le64(s.seed[0:8]) }
func (s *Source) seedWord1() uint64 { return le64(s.seed[8:16]) }

// Invoke performs one simulated call. The group shifts the latency profile so
// treatment effects are observable; occasional anomaly spikes are injected.
func (s *Source) Invoke(c Call) (Result, error) {
	rngFail := s.derivedRNG(c, 0xFA17)
	if rngFail.Float64() < s.failureRate {
		return Result{Status: "failed", At: s.now()}, ErrFlaky
	}

	profile, ok := s.profiles[c.Scenario]
	if !ok {
		profile = scenarioProfile{baseLatency: 120, jitter: 25, errorRate: 0.02}
	}
	rng := s.derivedRNG(c, 0xC0FFEE)

	latency := profile.baseLatency + normal(rng, 0, profile.jitter)
	if c.Group == string("treatment") {
		// Treatment trims a few milliseconds on average.
		latency -= profile.baseLatency * 0.08
	}
	anomaly, note := false, ""
	// ~4% of calls receive an anomaly spike (short-term fluctuation).
	if rng.Float64() < 0.04 {
		anomaly = true
		spike := profile.jitter * (4 + rng.Float64()*3)
		latency += spike
		note = "latency_spike"
	}
	if latency < 0 {
		latency = 0
	}

	isError := rng.Float64() < profile.errorRate
	if anomaly && rng.Float64() < 0.35 {
		isError = true
		note = joinNote(note, "error_burst")
	}

	return Result{
		LatencyMS: round2(latency),
		IsError:   isError,
		IsSuccess: !isError,
		Anomaly:   anomaly,
		Note:      note,
		Status:    "processed",
		At:        s.now(),
	}, nil
}
