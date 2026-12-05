package tool

import (
	"context"
	"fmt"
)

// MockTool is an in-process stand-in for a remote tool. Every instance owns
// a distinct source identity, and failKeys force an error so the fallback
// chain can be exercised deterministically.
type MockTool struct {
	name     string
	version  string
	sourceID string
	failKeys map[string]bool
}

func NewMock(name, version, sourceID string, failKeys ...string) *MockTool {
	fails := make(map[string]bool, len(failKeys))
	for _, key := range failKeys {
		fails[key] = true
	}
	return &MockTool{
		name:     name,
		version:  version,
		sourceID: sourceID,
		failKeys: fails,
	}
}

func (m *MockTool) Name() string     { return m.name }
func (m *MockTool) Version() string  { return m.version }
func (m *MockTool) SourceID() string { return m.sourceID }

func (m *MockTool) Call(_ context.Context, params map[string]any) (Output, error) {
	query, _ := params["q"].(string)
	if m.failKeys[query] {
		return Output{}, fmt.Errorf("tool %s failed for query %q", m.sourceID, query)
	}
	return Output{
		Content: map[string]any{
			"query": query,
			"item":  "answer-" + query,
		},
		Hops: []Hop{{Stage: KindOrigin, SourceID: m.sourceID, Version: m.version}},
	}, nil
}

// DegradedTool serves legacy content. Its origin hop remains intact; the
// service layer annotates the fallback transition and the original version.
type DegradedTool struct {
	inner *MockTool
}

func NewDegraded(name, version, sourceID string) *DegradedTool {
	return &DegradedTool{inner: NewMock(name, version, sourceID)}
}

func (d *DegradedTool) Name() string     { return d.inner.Name() }
func (d *DegradedTool) Version() string  { return d.inner.Version() }
func (d *DegradedTool) SourceID() string { return d.inner.SourceID() }

func (d *DegradedTool) Call(ctx context.Context, params map[string]any) (Output, error) {
	return d.inner.Call(ctx, params)
}
