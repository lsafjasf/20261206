package service

import (
	"encoding/json"

	"tooltrace/internal/digest"
)

// CallKey derives a stable identifier for a call so identical requests map
// to the same cache entry regardless of which source answers them.
func CallKey(q Query) (string, error) {
	canonical, err := json.Marshal(struct {
		ToolName string         `json:"toolName"`
		Params   map[string]any `json:"params"`
	}{ToolName: q.ToolName, Params: q.Params})
	if err != nil {
		return "", err
	}
	return digest.Content(string(canonical))
}
