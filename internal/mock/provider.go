package mock

import (
	"fmt"
	"strings"
	"time"

	"retrievalplan/internal/domain"
	"retrievalplan/internal/filter"
)

type Provider struct {
	records []domain.Record
	version string
}

type Stats struct {
	DatasetVersion  string          `json:"dataset_version"`
	TotalRecords    int             `json:"total_records"`
	Tenants         int             `json:"tenants"`
	Regions         int             `json:"regions"`
	Classifications int             `json:"classifications"`
	Defects         int             `json:"defects"`
	Sample          []domain.Record `json:"sample"`
}

type ScanResult struct {
	TotalMatched int
	IDs          []string
	Failures     []domain.RecordFailure
}

func New(size int) *Provider {
	if size < 100 {
		size = 100
	}
	if size > 100000 {
		size = 100000
	}
	records := make([]domain.Record, 0, size)
	for index := 0; index < size; index++ {
		records = append(records, makeRecord(index))
	}
	return &Provider{
		records: records,
		version: fmt.Sprintf("mock-v1-%d", size),
	}
}

func (p *Provider) DatasetVersion() string {
	return p.version
}

func (p *Provider) TotalRecords() int {
	return len(p.records)
}

func (p *Provider) Stats() Stats {
	tenants := make(map[string]bool)
	regions := make(map[string]bool)
	classes := make(map[string]bool)
	defects := 0
	for _, record := range p.records {
		tenants[record.Tenant] = true
		regions[record.Region] = true
		classes[record.Classification] = true
		if len(record.Defects) > 0 {
			defects++
		}
	}
	sampleSize := 3
	if len(p.records) < sampleSize {
		sampleSize = len(p.records)
	}
	return Stats{
		DatasetVersion:  p.version,
		TotalRecords:    len(p.records),
		Tenants:         len(tenants),
		Regions:         len(regions),
		Classifications: len(classes),
		Defects:         defects,
		Sample:          append([]domain.Record(nil), p.records[:sampleSize]...),
	}
}

func (p *Provider) Scan(conditions []domain.Condition) ScanResult {
	ids := make([]string, 0)
	var failures []domain.RecordFailure
	for _, record := range p.records {
		matched, recordFailures := filter.Evaluate(record, conditions)
		failures = append(failures, recordFailures...)
		if matched {
			ids = append(ids, record.ID)
		}
	}
	return ScanResult{TotalMatched: len(ids), IDs: ids, Failures: failures}
}

func (p *Provider) Recall(conditions []domain.Condition, limit int, includeRecords bool) domain.RecallResult {
	if limit <= 0 {
		limit = 1000
	}
	if limit > 10000 {
		limit = 10000
	}
	started := time.Now().UTC()
	records := make([]domain.Record, 0)
	ids := make([]string, 0)
	var failures []domain.RecordFailure
	totalMatched := 0
	for _, record := range p.records {
		matched, recordFailures := filter.Evaluate(record, conditions)
		failures = append(failures, recordFailures...)
		if !matched {
			continue
		}
		totalMatched++
		if len(ids) < limit {
			ids = append(ids, record.ID)
			if includeRecords {
				records = append(records, record)
			}
		}
	}
	return domain.RecallResult{
		DatasetVersion: p.version,
		TotalRecords:   len(p.records),
		TotalMatched:   totalMatched,
		Returned:       len(ids),
		Truncated:      totalMatched > limit,
		Records:        records,
		RecordIDs:      ids,
		Failures:       failures,
		StartedAt:      started,
		DurationMS:     time.Since(started).Milliseconds(),
	}
}

func (p *Provider) SampleRecords(limit int) []domain.Record {
	if limit <= 0 || limit > len(p.records) {
		limit = len(p.records)
	}
	return append([]domain.Record(nil), p.records[:limit]...)
}

func makeRecord(index int) domain.Record {
	tenants := []string{"acme", "globex", "initech", "umbrella"}
	departments := []string{"support", "finance", "engineering", "legal", "sales"}
	regions := []string{"CN", "HK", "SG", "US", "EU"}
	classifications := []string{"public", "internal", "confidential", "restricted"}
	statuses := []string{"open", "closed", "pending", "archived"}
	owners := []string{"alice", "bob", "carol", "dave", "erin", "frank", "grace", "heidi"}
	channels := []string{"portal", "email", "phone", "api", "agent"}
	tagPool := []string{"billing", "security", "latency", "export", "refund", "privacy", "compliance", "fraud"}

	created := time.Date(2025, time.January, 1, 8, 0, 0, 0, time.UTC).
		Add(time.Duration((index*11)%700)*24*time.Hour + time.Duration(index%24)*time.Hour)
	amount := float64(15+(index*97)%22500) / 10

	tagCount := 1 + index%3
	tags := make([]string, 0, tagCount)
	for offset := 0; offset < tagCount; offset++ {
		tags = append(tags, tagPool[(index+offset*7)%len(tagPool)])
	}

	record := domain.Record{
		ID:             fmt.Sprintf("doc-%05d", index),
		Tenant:         tenants[index%len(tenants)],
		Department:     departments[(index/3)%len(departments)],
		Region:         regions[(index/7)%len(regions)],
		Classification: classifications[(index/11)%len(classifications)],
		Status:         statuses[(index/17)%len(statuses)],
		Owner:          owners[(index/23)%len(owners)],
		CreatedAt:      created,
		Amount:         amount,
		Tags:           tags,
		Channel:        channels[(index/29)%len(channels)],
		Summary:        fmt.Sprintf("case %s for %s in %s", recordTagSummary(tags), departments[(index/3)%len(departments)], regions[(index/7)%len(regions)]),
	}
	if index%317 == 0 {
		record.Defects = append(record.Defects, "amount")
		record.Amount = "n/a"
	}
	if index%509 == 0 {
		record.Defects = append(record.Defects, "created_at")
	}
	if index%701 == 0 {
		record.Defects = append(record.Defects, "owner")
	}
	return record
}

func recordTagSummary(tags []string) string {
	return strings.Join(tags, "/")
}
