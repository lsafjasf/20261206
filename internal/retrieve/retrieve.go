// Package retrieve implements traced design-spec retrieval. Filtering always
// keys on the exact component identifier and the evidence release date;
// similar components never share rules automatically.
package retrieve

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"designspec/internal/domain"
	"designspec/internal/trace"
	"designspec/internal/versionx"
)

// Query is a retrieval request.
type Query struct {
	ComponentID string
	AsOf        time.Time
	Platform    string // "", domain.PlatformMobile or domain.PlatformDesktop
	Version     string // optional exact version pin
	TraceID     string
}

// QueryView is the serializable echo of a query.
type QueryView struct {
	ComponentID string `json:"component_id"`
	AsOf        string `json:"as_of"`
	Platform    string `json:"platform,omitempty"`
	Version     string `json:"version,omitempty"`
}

// Item is one evidence excerpt with its classification at the as-of date.
type Item struct {
	domain.Evidence
	Classification string `json:"classification"` // current | expired
	ExpiredReason  string `json:"expired_reason,omitempty"`
}

// FilteredRecord explains why an evidence record was excluded.
type FilteredRecord struct {
	Reason      string `json:"reason"`
	EvidenceID  string `json:"evidence_id"`
	ComponentID string `json:"component_id"`
	Version     string `json:"version"`
	Detail      string `json:"detail,omitempty"`
}

// Summary counts pipeline outcomes.
type Summary struct {
	EvidenceTotal      int `json:"evidence_total"`
	ComponentMatched   int `json:"component_matched"`
	ReleasedByDate     int `json:"released_by_date"`
	AfterVersionPin    int `json:"after_version_pin"`
	AfterPlatformScope int `json:"after_platform_scope"`
	CurrentExcerpts    int `json:"current_excerpts"`
	ExpiredItems       int `json:"expired_items"`
	ExcludedFuture     int `json:"excluded_future_release"`
	ExcludedSimilar    int `json:"excluded_similar_components"`
}

// Result is the traceable retrieval output.
type Result struct {
	TraceID      string            `json:"trace_id"`
	Query        QueryView         `json:"query"`
	Component    *domain.Component `json:"component,omitempty"`
	Excerpts     []Item            `json:"excerpts"`
	ExpiredItems []Item            `json:"expired_items"`
	FilteredOut  []FilteredRecord  `json:"filtered_out"`
	Trace        []trace.Step      `json:"trace"`
	Summary      Summary           `json:"summary"`
}

// Service performs retrievals against a Dataset.
type Service struct {
	Dataset *domain.Dataset
}

// NewService creates a retrieval service.
func NewService(d *domain.Dataset) *Service { return &Service{Dataset: d} }

// Retrieve runs the full filtered, classified and traced pipeline.
func (s *Service) Retrieve(q Query, tr *trace.Tracer) (*Result, error) {
	q.ComponentID = strings.TrimSpace(q.ComponentID)
	if q.ComponentID == "" {
		return nil, errors.New("component_id is required")
	}
	if q.Platform != "" && q.Platform != domain.PlatformMobile && q.Platform != domain.PlatformDesktop {
		return nil, fmt.Errorf("unsupported platform %q", q.Platform)
	}
	asOf := time.Date(q.AsOf.Year(), q.AsOf.Month(), q.AsOf.Day(), 0, 0, 0, 0, q.AsOf.Location())

	compIndex := map[string]domain.Component{}
	for _, c := range s.Dataset.Components {
		compIndex[c.ComponentID] = c
	}
	comp, ok := compIndex[q.ComponentID]
	if !ok {
		return nil, fmt.Errorf("%w: %q (known: %s)", domain.ErrUnknownComponent, q.ComponentID, strings.Join(componentIDs(s.Dataset.Components), ", "))
	}

	if tr == nil {
		tr = trace.New(q.TraceID)
	}
	if q.TraceID == "" {
		q.TraceID = tr.TraceID()
	}

	res := &Result{
		TraceID:      q.TraceID,
		Query:        QueryView{ComponentID: q.ComponentID, AsOf: asOf.Format(domain.DateLayout), Platform: q.Platform, Version: q.Version},
		Component:    &comp,
		Excerpts:     []Item{},
		ExpiredItems: []Item{},
		FilteredOut:  []FilteredRecord{},
	}
	sum := &res.Summary
	sum.EvidenceTotal = len(s.Dataset.Evidence)

	tr.Add("load", "loaded_mock_corpus", sum.EvidenceTotal, map[string]any{
		"components": len(s.Dataset.Components),
		"as_of":      res.Query.AsOf,
	})

	// Stage 1: exact component identity. Similar ids are explicitly excluded
	// and never matched via name similarity or the SimilarTo metadata.
	similarSet := map[string]bool{}
	for _, id := range comp.SimilarTo {
		similarSet[id] = true
	}
	var byComponent []domain.Evidence
	for _, e := range s.Dataset.Evidence {
		if e.ComponentID != q.ComponentID {
			if similarSet[e.ComponentID] {
				sum.ExcludedSimilar++
				res.FilteredOut = append(res.FilteredOut, FilteredRecord{
					Reason: "similar_component_not_shared", EvidenceID: e.EvidenceID,
					ComponentID: e.ComponentID, Version: e.Version,
					Detail: "相似组件规则不得自动共用；仅按精确 component_id 检索",
				})
			}
			continue
		}
		byComponent = append(byComponent, e)
	}
	sum.ComponentMatched = len(byComponent)
	tr.Add("component_filter", "exact_component_id_match", sum.ComponentMatched, map[string]any{
		"query_component":    q.ComponentID,
		"similar_registered": comp.SimilarTo,
		"similar_excluded":   sum.ExcludedSimilar,
		"matching_rule":      "exact component_id only; no fuzzy/similarity inheritance",
	})

	// Stage 2: release-date filter (evidence released on/before as-of).
	var released []domain.Evidence
	for _, e := range byComponent {
		releasedAt, err := e.ReleasedTime()
		if err != nil {
			return nil, fmt.Errorf("bad released_at on %s: %w", e.EvidenceID, err)
		}
		if releasedAt.After(asOf) {
			sum.ExcludedFuture++
			res.FilteredOut = append(res.FilteredOut, FilteredRecord{
				Reason: "future_release", EvidenceID: e.EvidenceID, ComponentID: e.ComponentID,
				Version: e.Version, Detail: fmt.Sprintf("released_at %s is after as_of %s", e.ReleasedAt, res.Query.AsOf),
			})
			continue
		}
		released = append(released, e)
	}
	sum.ReleasedByDate = len(released)
	tr.Add("release_date_filter", "released_on_or_before_as_of", sum.ReleasedByDate, map[string]any{
		"as_of":           res.Query.AsOf,
		"excluded_future": sum.ExcludedFuture,
		"filter_field":    "released_at",
	})

	// Stage 3: optional exact version pin.
	scoped := released
	if q.Version != "" {
		var pinned []domain.Evidence
		for _, e := range released {
			if e.Version == q.Version {
				pinned = append(pinned, e)
			} else {
				res.FilteredOut = append(res.FilteredOut, FilteredRecord{
					Reason: "version_pin_mismatch", EvidenceID: e.EvidenceID, ComponentID: e.ComponentID,
					Version: e.Version, Detail: fmt.Sprintf("pinned version %s", q.Version),
				})
			}
		}
		scoped = pinned
		sum.AfterVersionPin = len(scoped)
		tr.Add("version_filter", "exact_version_pin", len(scoped), map[string]any{"pinned_version": q.Version})
	}

	// Stage 4: platform / scope filter.
	var platformed []domain.Evidence
	for _, e := range scoped {
		if !e.AppliesToPlatform(q.Platform) {
			res.FilteredOut = append(res.FilteredOut, FilteredRecord{
				Reason: "platform_scope_mismatch", EvidenceID: e.EvidenceID, ComponentID: e.ComponentID,
				Version: e.Version, Detail: fmt.Sprintf("platforms %v do not include %q", e.Platforms, q.Platform),
			})
			continue
		}
		platformed = append(platformed, e)
	}
	sum.AfterPlatformScope = len(platformed)
	tr.Add("scope_filter", "platform_scope", len(platformed), map[string]any{"platform": q.Platform})

	// Stage 5: classify current vs expired at the as-of date.
	for _, e := range platformed {
		item := Item{Evidence: e}
		expires, hasExpiry, err := e.ExpiresTime()
		if err != nil {
			return nil, fmt.Errorf("bad expires_at on %s: %w", e.EvidenceID, err)
		}
		isExpired := (hasExpiry && !expires.After(asOf)) || e.Status == domain.StatusSuperseded && hasExpiry && !expires.After(asOf)
		if isExpired {
			item.Classification = "expired"
			if e.SupersededBy != "" {
				item.ExpiredReason = fmt.Sprintf("superseded by %s (expires_at %s)", e.SupersededBy, e.ExpiresAt)
			} else {
				item.ExpiredReason = fmt.Sprintf("expired at %s", e.ExpiresAt)
			}
			res.ExpiredItems = append(res.ExpiredItems, item)
		} else {
			item.Classification = "current"
			res.Excerpts = append(res.Excerpts, item)
		}
	}
	sum.CurrentExcerpts = len(res.Excerpts)
	sum.ExpiredItems = len(res.ExpiredItems)

	sortItemsCurrent(res.Excerpts)
	sortItemsExpired(res.ExpiredItems)

	tr.Add("classify", "split_current_and_expired", sum.CurrentExcerpts+sum.ExpiredItems, map[string]any{
		"current": sum.CurrentExcerpts, "expired": sum.ExpiredItems,
	})
	tr.Add("assemble", "traceable_output", sum.CurrentExcerpts+sum.ExpiredItems, map[string]any{
		"each_item_carries": "evidence_id, component_id, version, released_at, source path/section/sha256",
	})
	res.Trace = tr.Steps()
	return res, nil
}

func sortItemsCurrent(items []Item) {
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].RuleKey != items[j].RuleKey {
			return items[i].RuleKey < items[j].RuleKey
		}
		return items[i].EvidenceID < items[j].EvidenceID
	})
}

func sortItemsExpired(items []Item) {
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].ExpiresAt != items[j].ExpiresAt {
			return items[i].ExpiresAt > items[j].ExpiresAt
		}
		return versionx.Compare(items[i].Version, items[j].Version) > 0
	})
}

func componentIDs(comps []domain.Component) []string {
	out := make([]string, 0, len(comps))
	for _, c := range comps {
		out = append(out, c.ComponentID)
	}
	sort.Strings(out)
	return out
}
