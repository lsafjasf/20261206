package recall

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"rewriteguard/internal/domain"
)

var (
	ErrSourceNotFound = errors.New("recall source not found")
	ErrSourceInvalid  = errors.New("recall source is invalid")
)

// Engine owns the local corpus and applies each source's own constraints.
type Engine struct {
	corpus []product
}

// NewEngine returns the deterministic local recall corpus.
func NewEngine() *Engine {
	return &Engine{corpus: builtinCorpus()}
}

// Run creates a side-by-side recall group. requested may be empty (all valid
// sources) or a subset of "original" plus valid rewrite ids. Invalid rewrite
// ids are rejected so no source can silently disappear from the response.
func (e *Engine) Run(
	snapshot domain.QuerySnapshot,
	variants []domain.RewriteVariant,
	requested []string,
	limit int,
	now time.Time,
) (domain.RecallGroup, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	valid := make(map[string]domain.RewriteVariant, len(variants))
	for _, rw := range variants {
		if rw.Status == domain.StatusValid {
			valid[rw.ID] = rw
		}
	}
	selected, err := chooseSources(requested, variants, valid)
	if err != nil {
		return domain.RecallGroup{}, err
	}

	group := domain.RecallGroup{
		SnapshotID:     snapshot.ID,
		SnapshotDigest: snapshot.Digest,
		OriginalText:   snapshot.Original.Text,
		Status:         domain.SnapshotCompleted,
		MergeMode:      "per_source",
		ExecutedAt:     now,
		Sources:        make([]domain.SourceRecall, 0, len(selected)+1),
	}
	group.Sources = append(group.Sources, domain.SourceRecall{
		SourceID:       domain.SourceOriginal,
		SourceKind:     "original",
		SnapshotID:     snapshot.ID,
		SnapshotDigest: snapshot.Digest,
		Label:          "原问句（不做改写）",
		SourceText:     snapshot.Original.Text,
		Constraints:    domain.CloneConstraints(snapshot.Original.Constraints),
		Results:        e.recall(domain.SourceOriginal, snapshot.Original.Constraints, limit),
	})

	for _, id := range selected {
		rw := valid[id]
		results := e.recall(rw.ID, rw.Constraints, limit)
		group.Sources = append(group.Sources, domain.SourceRecall{
			SourceID:        rw.ID,
			SourceKind:      "rewrite",
			SnapshotID:      snapshot.ID,
			SnapshotDigest:  snapshot.Digest,
			RewriteVersion:  rw.Version,
			Strategy:        rw.Strategy,
			Label:           rw.Label,
			SourceText:      rw.Text,
			ScopeBroadened:  rw.ScopeBroadened,
			NegationChanged: rw.NegationChanged,
			Constraints:     domain.CloneConstraints(rw.Constraints),
			Results:         results,
		})
	}
	for i := range group.Sources {
		group.Sources[i].ResultCount = len(group.Sources[i].Results)
	}
	group.SourceCount = len(group.Sources)
	return group, nil
}

func chooseSources(requested []string, variants []domain.RewriteVariant, valid map[string]domain.RewriteVariant) ([]string, error) {
	if len(requested) == 0 {
		ids := make([]string, 0, len(valid))
		for id := range valid {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		return ids, nil
	}
	seen := make(map[string]struct{}, len(requested))
	out := make([]string, 0, len(requested))
	for _, raw := range requested {
		id := strings.TrimSpace(raw)
		if id == "" {
			return nil, fmt.Errorf("%w: empty source id", ErrSourceNotFound)
		}
		if id == domain.SourceOriginal {
			// The original is always shown alongside rewrites.
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		if _, ok := valid[id]; !ok {
			for _, rw := range variants {
				if rw.ID == id {
					return nil, fmt.Errorf("%w: %s", ErrSourceInvalid, id)
				}
			}
			return nil, fmt.Errorf("%w: %s", ErrSourceNotFound, id)
		}
		out = append(out, id)
	}
	return out, nil
}

func (e *Engine) recall(sourceID string, constraints []domain.Constraint, limit int) []domain.RecallItem {
	out := make([]domain.RecallItem, 0)
	for _, item := range e.corpus {
		if matches(item, constraints) {
			out = append(out, item.item(sourceID))
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Price != out[j].Price {
			return out[i].Price < out[j].Price
		}
		return out[i].ID < out[j].ID
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

func matches(p product, constraints []domain.Constraint) bool {
	for _, c := range constraints {
		switch c.Field {
		case "category":
			values := lowerSet(c.Values)
			if _, ok := values[strings.ToLower(p.category)]; !ok {
				return false
			}
		case "price_max":
			if c.Operator != "lte" || len(c.Values) == 0 {
				continue
			}
			max, err := strconv.Atoi(c.Values[0])
			if err != nil {
				return false
			}
			if p.price > max {
				return false
			}
		case "negation":
			if !c.Negation && c.Operator != "not_contains" {
				continue
			}
			for _, target := range c.Values {
				if productContains(p, target) {
					return false
				}
			}
		}
	}
	return true
}

func productContains(p product, target string) bool {
	needle := strings.ToLower(strings.TrimSpace(target))
	if needle == "" {
		return false
	}
	if strings.Contains(strings.ToLower(p.title), needle) {
		return true
	}
	for _, tag := range p.tags {
		if strings.Contains(strings.ToLower(tag), needle) {
			return true
		}
	}
	for _, feature := range p.features {
		if strings.Contains(strings.ToLower(feature), needle) {
			return true
		}
	}
	return false
}

func lowerSet(values []string) map[string]struct{} {
	out := make(map[string]struct{}, len(values))
	for _, v := range values {
		out[strings.ToLower(strings.TrimSpace(v))] = struct{}{}
	}
	return out
}
