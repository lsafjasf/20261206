package main

import (
	"fmt"
	"hash/fnv"
	"math"
)

// mockModel is a local stand-in for an upstream model. It produces
// deterministic but varied confidence outputs per (task, version, query)
// so calibration behavior can be exercised without external calls.
type mockModel struct{}

// answer returns a mock answer and a confidence in [0.05, 0.99].
// The version string perturbs the hash so different versions of the same
// task yield different confidence profiles.
func (mockModel) answer(task, version, query string) (string, float64) {
	h := fnv.New64a()
	_, _ = h.Write([]byte(task))
	_, _ = h.Write([]byte{0})
	_, _ = h.Write([]byte(version))
	_, _ = h.Write([]byte{0})
	_, _ = h.Write([]byte(query))
	sum := h.Sum64()
	// Map the hash into [0.05, 0.99] with a mild spread so both high and
	// low confidence outputs occur across queries.
	unit := float64(sum%10000) / 10000.0
	confidence := 0.05 + 0.94*unit
	confidence = math.Round(confidence*100) / 100
	answer := fmt.Sprintf("mock-answer[%s:%s]#%04x", task, version, sum%0xffff)
	return answer, confidence
}
