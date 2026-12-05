package vswitch

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"
)

// DiffScope describes where two streamed responses diverge.
type DiffScope struct {
	ChunksA       int      `json:"chunks_a"`
	ChunksB       int      `json:"chunks_b"`
	DiffChunkIdx  []int    `json:"diff_chunk_indexes"`
	FieldsOnlyInB []string `json:"fields_only_in_b"`
}

// DiffReport is the reviewable outcome of comparing two mock streams:
// it preserves the diff scope, the processing status of each side and
// the caller that requested the comparison.
type DiffReport struct {
	ID       string    `json:"id"`
	Caller   string    `json:"caller"`
	Prompt   string    `json:"prompt"`
	VersionA string    `json:"version_a"`
	VersionB string    `json:"version_b"`
	Scope    DiffScope `json:"scope"`
	StatusA  string    `json:"status_a"`
	StatusB  string    `json:"status_b"`
	Status   string    `json:"status"` // completed | partial
	At       time.Time `json:"at"`
}

// MockProvider serves deterministic streaming responses whose chunk
// schema depends on the version's capabilities, so two versions can be
// compared side by side without any external dependency.
type MockProvider struct {
	versions map[string]Version
}

// NewMockProvider builds a mock from the same registry versions.
func NewMockProvider(versions []Version) *MockProvider {
	m := &MockProvider{versions: map[string]Version{}}
	for _, v := range versions {
		m.versions[v.Name] = v
	}
	return m
}

func (m *MockProvider) chunk(version Version, index int, token string) map[string]any {
	out := map[string]any{"index": index, "delta": token}
	if version.Supports("usage") {
		out["usage"] = map[string]any{"tokens": index + 1}
	}
	if version.Supports("trace") {
		out["trace_id"] = fmt.Sprintf("tr-%s-%d", version.Name, index)
	}
	return out
}

// Stream emits one JSON line per token to fn, shaped by the version's
// capabilities. Callers (e.g. the SSE handler) decide the wire format.
func (m *MockProvider) Stream(ctx context.Context, version, prompt string, fn func(line string) error) error {
	v, ok := m.versions[version]
	if !ok {
		return fmt.Errorf("unknown mock version %q", version)
	}
	tokens := strings.Fields(prompt)
	if len(tokens) == 0 {
		tokens = []string{"(empty)"}
	}
	for i, tok := range tokens {
		if err := ctx.Err(); err != nil {
			return err
		}
		payload, err := json.Marshal(m.chunk(v, i, tok))
		if err != nil {
			return err
		}
		if err := fn(string(payload)); err != nil {
			return err
		}
	}
	return nil
}

// Compare runs the same prompt through two versions and records the
// diff scope, per-side processing status and the caller.
func (m *MockProvider) Compare(ctx context.Context, caller, prompt, versionA, versionB string) (*DiffReport, error) {
	collect := func(version string) ([]string, string) {
		var lines []string
		err := m.Stream(ctx, version, prompt, func(line string) error {
			lines = append(lines, line)
			return nil
		})
		if err != nil {
			return lines, "error: " + err.Error()
		}
		return lines, "ok"
	}
	a, statusA := collect(versionA)
	b, statusB := collect(versionB)

	scope := DiffScope{
		ChunksA:       len(a),
		ChunksB:       len(b),
		DiffChunkIdx:  []int{},
		FieldsOnlyInB: []string{},
	}
	shared := min(len(a), len(b))
	for i := 0; i < shared; i++ {
		if a[i] != b[i] {
			scope.DiffChunkIdx = append(scope.DiffChunkIdx, i)
		}
	}
	for i := shared; i < max(len(a), len(b)); i++ {
		scope.DiffChunkIdx = append(scope.DiffChunkIdx, i)
	}
	keysA := jsonKeys(a)
	onlyB := map[string]bool{}
	for k := range jsonKeys(b) {
		if !keysA[k] {
			onlyB[k] = true
		}
	}
	for k := range onlyB {
		scope.FieldsOnlyInB = append(scope.FieldsOnlyInB, k)
	}
	sort.Strings(scope.FieldsOnlyInB)

	status := "completed"
	if statusA != "ok" || statusB != "ok" {
		status = "partial"
	}
	return &DiffReport{
		ID:       newID("cmp"),
		Caller:   caller,
		Prompt:   prompt,
		VersionA: versionA,
		VersionB: versionB,
		Scope:    scope,
		StatusA:  statusA,
		StatusB:  statusB,
		Status:   status,
		At:       time.Now(),
	}, nil
}

func jsonKeys(lines []string) map[string]bool {
	out := map[string]bool{}
	for _, line := range lines {
		var obj map[string]any
		if err := json.Unmarshal([]byte(line), &obj); err != nil {
			continue
		}
		for k := range obj {
			out[k] = true
		}
	}
	return out
}
