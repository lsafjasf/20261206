package warmup

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"
)

type rawAccessRecord struct {
	Query          string   `json:"query"`
	Key            string   `json:"key"`
	Name           string   `json:"name"`
	Source         string   `json:"source"`
	RequestCount   *int64   `json:"request_count"`
	Hits           *int64   `json:"hits"`
	AccessCount    *int64   `json:"access_count"`
	AvgLatencyMS   *float64 `json:"avg_latency_ms"`
	LatencyMS      *float64 `json:"latency_ms"`
	Latency        *float64 `json:"latency"`
	CacheableRatio *float64 `json:"cacheable_ratio"`
}

type rawSnapshot struct {
	GeneratedAt  string            `json:"generated_at"`
	WindowHours  float64           `json:"window_hours"`
	Source       string            `json:"source"`
	ModelVersion string            `json:"model_version"`
	Records      []rawAccessRecord `json:"records"`
	Queries      []rawAccessRecord `json:"queries"`
	Data         []rawAccessRecord `json:"data"`
}

// LoadSnapshot reads the local access mock. It accepts either a top-level
// array or an object with records, queries, or data.
func LoadSnapshot(path string) (AccessSnapshot, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return AccessSnapshot{}, fmt.Errorf("read access mock: %w", err)
	}

	var records []rawAccessRecord
	envelope := rawSnapshot{}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return AccessSnapshot{}, fmt.Errorf("access mock is empty")
	}
	if trimmed[0] == '[' {
		if err := json.Unmarshal(trimmed, &records); err != nil {
			return AccessSnapshot{}, fmt.Errorf("decode access mock: %w", err)
		}
	} else {
		if err := json.Unmarshal(trimmed, &envelope); err != nil {
			return AccessSnapshot{}, fmt.Errorf("decode access mock: %w", err)
		}
		records = envelope.Records
		if len(records) == 0 {
			records = envelope.Queries
		}
		if len(records) == 0 {
			records = envelope.Data
		}
	}
	if len(records) == 0 {
		return AccessSnapshot{}, fmt.Errorf("access mock contains no query records")
	}

	windowHours := envelope.WindowHours
	if windowHours <= 0 {
		windowHours = 24
	}
	source := envelope.Source
	if source == "" {
		source = "local_mock:" + path
	}
	generatedAt := parseOptionalTime(envelope.GeneratedAt)

	snapshot := AccessSnapshot{
		GeneratedAt:  generatedAt,
		WindowHours:  windowHours,
		Source:       source,
		ModelVersion: envelope.ModelVersion,
		Records:      make([]AccessRecord, 0, len(records)),
	}
	seen := make(map[string]struct{}, len(records))
	for i, rawRecord := range records {
		record, err := normalizeRecord(rawRecord, source, i)
		if err != nil {
			return AccessSnapshot{}, err
		}
		if _, exists := seen[record.Query]; exists {
			return AccessSnapshot{}, fmt.Errorf("duplicate query %q in access mock", record.Query)
		}
		seen[record.Query] = struct{}{}
		snapshot.Records = append(snapshot.Records, record)
	}
	sort.Slice(snapshot.Records, func(i, j int) bool {
		return snapshot.Records[i].Query < snapshot.Records[j].Query
	})
	return snapshot, nil
}

func normalizeRecord(raw rawAccessRecord, fallbackSource string, index int) (AccessRecord, error) {
	query := firstNonEmpty(raw.Query, raw.Key, raw.Name)
	if query == "" {
		return AccessRecord{}, fmt.Errorf("access record %d has no query", index)
	}
	if raw.RequestCount == nil && raw.Hits == nil && raw.AccessCount == nil {
		return AccessRecord{}, fmt.Errorf("query %q has no request_count or hits", query)
	}
	if raw.AvgLatencyMS == nil && raw.LatencyMS == nil && raw.Latency == nil {
		return AccessRecord{}, fmt.Errorf("query %q has no latency", query)
	}

	record := AccessRecord{
		Query:          query,
		Source:         firstNonEmpty(raw.Source, fallbackSource),
		CacheableRatio: 1,
	}
	switch {
	case raw.RequestCount != nil:
		record.RequestCount = *raw.RequestCount
	case raw.Hits != nil:
		record.RequestCount = *raw.Hits
	case raw.AccessCount != nil:
		record.RequestCount = *raw.AccessCount
	}
	switch {
	case raw.AvgLatencyMS != nil:
		record.AvgLatencyMS = *raw.AvgLatencyMS
	case raw.LatencyMS != nil:
		record.AvgLatencyMS = *raw.LatencyMS
	case raw.Latency != nil:
		record.AvgLatencyMS = *raw.Latency
	}
	if raw.CacheableRatio != nil {
		record.CacheableRatio = *raw.CacheableRatio
	}
	if record.RequestCount < 0 {
		return AccessRecord{}, fmt.Errorf("query %q has negative request count", query)
	}
	if record.AvgLatencyMS <= 0 {
		return AccessRecord{}, fmt.Errorf("query %q latency must be positive", query)
	}
	if record.CacheableRatio < 0 || record.CacheableRatio > 1 {
		return AccessRecord{}, fmt.Errorf("query %q cacheable_ratio must be between 0 and 1", query)
	}
	return record, nil
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func parseOptionalTime(value string) time.Time {
	if value == "" {
		return time.Time{}
	}
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return time.Time{}
	}
	return parsed.UTC()
}
