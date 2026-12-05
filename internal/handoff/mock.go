package handoff

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"sync/atomic"
	"time"
)

//go:embed testdata/protocol_samples.json
var embeddedSamples []byte

type MockSample struct {
	ID                 string                     `json:"id"`
	Label              string                     `json:"label"`
	Description        string                     `json:"description"`
	ToolVersion        string                     `json:"tool_version"`
	CheckpointVersion  uint64                     `json:"checkpoint_version"`
	BaseCheckpoint     uint64                     `json:"base_checkpoint"`
	LeaseExpirySeconds int                        `json:"lease_expiry_seconds"`
	OriginAgentID      string                     `json:"origin_agent_id"`
	Parameters         map[string]json.RawMessage `json:"parameters"`
	Candidate          json.RawMessage            `json:"candidate"`
	Plan               json.RawMessage            `json:"plan"`
}

func LoadMockSamples() ([]MockSample, error) {
	var samples []MockSample
	if err := json.Unmarshal(embeddedSamples, &samples); err != nil {
		return nil, fmt.Errorf("decode protocol samples: %w", err)
	}
	return samples, nil
}

func FindMockSample(id string) (MockSample, error) {
	samples, err := LoadMockSamples()
	if err != nil {
		return MockSample{}, err
	}
	for _, sample := range samples {
		if sample.ID == id {
			sample.Parameters = cloneRawMap(sample.Parameters)
			sample.Candidate = cloneJSON(sample.Candidate)
			sample.Plan = cloneJSON(sample.Plan)
			return sample, nil
		}
	}
	return MockSample{}, errors.New("mock sample not found")
}

var sampleRunCounter atomic.Uint64

func (s *Service) RunMockSample(id string) (SubmitResult, error) {
	sample, err := FindMockSample(id)
	if err != nil {
		return SubmitResult{}, err
	}
	now := s.now().UTC()
	taskID := fmt.Sprintf("mock-%s-%d-%d", sample.ID, now.UnixNano(), sampleRunCounter.Add(1))
	initialPlan := json.RawMessage(fmt.Sprintf(
		`{"summary":"checkpoint %d baseline","state":"committed"}`, sample.CheckpointVersion))
	initialCandidate := json.RawMessage(
		`{"summary":"prior committed result","state":"committed"}`)

	if _, err := s.CreateCheckpoint(taskID, sample.CheckpointVersion, initialCandidate, initialPlan); err != nil {
		return SubmitResult{}, err
	}

	expiry := sample.LeaseExpirySeconds
	if expiry == 0 {
		expiry = 900
	}
	sub := Submission{
		TaskID:        taskID,
		SubagentID:    "nested-" + sample.ID,
		OriginAgentID: sample.OriginAgentID,
		Tool: ToolDescriptor{
			Name:    ToolName,
			Version: sample.ToolVersion,
		},
		Lease: Lease{
			ID:         "lease-" + taskID,
			TaskID:     taskID,
			SubagentID: "nested-" + sample.ID,
			Checkpoint: sample.BaseCheckpoint,
			Status:     "active",
			ExpiresAt:  now.Add(time.Duration(expiry) * time.Second),
		},
		Checkpoint: sample.BaseCheckpoint,
		Parameters: cloneRawMap(sample.Parameters),
		Candidate:  cloneJSON(sample.Candidate),
		Plan:       cloneJSON(sample.Plan),
	}
	if sub.OriginAgentID == "" {
		sub.OriginAgentID = "root-agent"
	}
	return s.Submit(sub)
}
