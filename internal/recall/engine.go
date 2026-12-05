// Package recall expands queries against locked terminology and tags every
// hit with the mapping version it came from. Hits that share a surface with
// an unresolved conflict are marked as contaminated.
package recall

import (
	"strings"
	"time"

	"termsvc/internal/domain"
	"termsvc/internal/regional"
)

// RunResult is the output of one recall run.
type RunResult struct {
	Tags           []domain.HitTag `json:"tags"`
	Contaminated   bool            `json:"contaminated"`
	MappingVersion int             `json:"mappingVersion"`
	RegionApplied  []string        `json:"regionApplied,omitempty"`
}

// Engine runs terminology recall against one mapping state at a time.
type Engine struct {
	regions *regional.Provider
}

func NewEngine(regions *regional.Provider) *Engine {
	return &Engine{regions: regions}
}

// Expand matches every locked term surface in text against the mapping.
func (e *Engine) Expand(state *domain.MappingState, text, region string) RunResult {
	conflictSurfaces := map[string]domain.Conflict{}
	for _, c := range state.Conflicts {
		if c.Resolved {
			continue
		}
		if c.Surface != "" {
			conflictSurfaces[strings.ToLower(c.Surface)] = c
		}
	}

	res := RunResult{MappingVersion: state.Version}
	seen := map[string]bool{}
	for _, term := range state.Terms {
		if term.Status != domain.StatusLocked || term.Preferred == "" {
			continue
		}
		for _, surface := range term.Surfaces() {
			if !ContainsSurface(text, surface) || seen[term.ID+"|"+surface] {
				continue
			}
			seen[term.ID+"|"+surface] = true

			translation := term.Preferred
			if region != "" && e.regions != nil {
				if v, ok := e.regions.Lookup(state.LanguagePair, state.Domain, region, surface); ok {
					translation = v.Translation
					res.RegionApplied = append(res.RegionApplied, surface+"->"+v.Region)
				}
			}

			tag := domain.HitTag{
				TermID:      term.ID,
				Version:     state.Version,
				Surface:     surface,
				Translation: translation,
			}
			if c, ok := conflictSurfaces[strings.ToLower(surface)]; ok {
				tag.Contaminated = true
				res.Contaminated = true
				_ = c
			}
			res.Tags = append(res.Tags, tag)
		}
	}
	return res
}

// Retag re-runs a query after rollback and stamps the previous version.
func (e *Engine) Retag(state *domain.MappingState, q *domain.RegisteredQuery) RunResult {
	previous := 0
	if q.LastRun != nil {
		previous = q.LastRun.Version
	}
	return e.RetagWithVersion(state, q, previous)
}

// RetagWithVersion re-runs a query and stamps an explicit previous version.
func (e *Engine) RetagWithVersion(state *domain.MappingState, q *domain.RegisteredQuery, previous int) RunResult {
	res := e.Expand(state, q.Text, q.Region)
	now := time.Now().UTC()
	for i := range res.Tags {
		if previous != state.Version {
			res.Tags[i].RetaggedFrom = previous
			t := now
			res.Tags[i].RetaggedAt = &t
		}
	}
	return res
}
