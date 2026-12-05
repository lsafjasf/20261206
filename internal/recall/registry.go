package recall

import (
	"fmt"
	"time"

	"termsvc/internal/domain"
	"termsvc/internal/store"
)

// Registry persists registered queries and their latest run records.
type Registry struct {
	store  *store.Store
	engine *Engine
}

func NewRegistry(st *store.Store, engine *Engine) *Registry {
	return &Registry{store: st, engine: engine}
}

// Register adds a query and runs it immediately.
func (r *Registry) Register(state *domain.MappingState, text, region string) (*domain.RegisteredQuery, error) {
	queries, err := r.store.LoadQueries()
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	q := domain.RegisteredQuery{
		ID:           fmt.Sprintf("q-%d", len(queries)+1),
		LanguagePair: state.LanguagePair,
		Domain:       state.Domain,
		Region:       region,
		Text:         text,
		CreatedAt:    now,
	}
	res := r.engine.Expand(state, text, region)
	q.RunCount = 1
	q.LastRun = &domain.RunRecord{
		At:       now,
		Version:  res.MappingVersion,
		Reason:   "registered",
		HitCount: len(res.Tags),
		Tags:     res.Tags,
	}
	queries = append(queries, q)
	if err := r.store.SaveQueries(queries); err != nil {
		return nil, err
	}
	return &q, nil
}

// List returns all registered queries, optionally filtered by mapping.
func (r *Registry) List(languagePair, dom string) ([]domain.RegisteredQuery, error) {
	queries, err := r.store.LoadQueries()
	if err != nil {
		return nil, err
	}
	if languagePair == "" && dom == "" {
		return queries, nil
	}
	var out []domain.RegisteredQuery
	for _, q := range queries {
		if (languagePair == "" || q.LanguagePair == languagePair) &&
			(dom == "" || q.Domain == dom) {
			out = append(out, q)
		}
	}
	return out, nil
}

// Related finds registered queries whose text references any of the given
// term surfaces. Only related queries need to be re-run after a change.
func (r *Registry) Related(languagePair, dom string, surfaces []string) ([]domain.RegisteredQuery, error) {
	queries, err := r.List(languagePair, dom)
	if err != nil {
		return nil, err
	}
	var out []domain.RegisteredQuery
	for _, q := range queries {
		for _, sf := range surfaces {
			if ContainsSurface(q.Text, sf) {
				out = append(out, q)
				break
			}
		}
	}
	return out, nil
}

// RerunRelated re-executes only queries related to the changed surfaces and
// persists the new run records. Returns the updated queries.
func (r *Registry) RerunRelated(state *domain.MappingState, surfaces []string, reason string) ([]domain.RegisteredQuery, error) {
	queries, err := r.store.LoadQueries()
	if err != nil {
		return nil, err
	}
	relatedIDs := map[string]bool{}
	var rerun []domain.RegisteredQuery
	for i := range queries {
		q := &queries[i]
		if q.LanguagePair != state.LanguagePair || q.Domain != state.Domain {
			continue
		}
		hit := false
		for _, sf := range surfaces {
			if ContainsSurface(q.Text, sf) {
				hit = true
				break
			}
		}
		if !hit {
			continue
		}
		relatedIDs[q.ID] = true
		res := r.engine.Expand(state, q.Text, q.Region)
		now := time.Now().UTC()
		q.RunCount++
		q.LastRun = &domain.RunRecord{
			At:       now,
			Version:  state.Version,
			Reason:   reason,
			HitCount: len(res.Tags),
			Tags:     res.Tags,
		}
		rerun = append(rerun, *q)
	}
	if len(relatedIDs) == 0 {
		return nil, nil
	}
	if err := r.store.SaveQueries(queries); err != nil {
		return nil, err
	}
	return rerun, nil
}

// RetagForRollback re-runs every query of the mapping after a rollback and
// stamps retagged-from markers on the hits.
func (r *Registry) RetagForRollback(state *domain.MappingState) ([]domain.RegisteredQuery, error) {
	return r.RetagForRollbackWithBaseline(state, nil)
}

// RetagForRollbackWithBaseline uses the captured pre-rollback run versions so
// markers survive the incremental rerun performed inside the version commit.
func (r *Registry) RetagForRollbackWithBaseline(state *domain.MappingState, baseline map[string]int) ([]domain.RegisteredQuery, error) {
	queries, err := r.store.LoadQueries()
	if err != nil {
		return nil, err
	}
	var retagged []domain.RegisteredQuery
	touched := false
	for i := range queries {
		q := &queries[i]
		if q.LanguagePair != state.LanguagePair || q.Domain != state.Domain {
			continue
		}
		previous := 0
		if baseline != nil {
			previous = baseline[q.ID]
		} else if q.LastRun != nil {
			previous = q.LastRun.Version
		}
		res := r.engine.RetagWithVersion(state, q, previous)
		now := time.Now().UTC()
		q.RunCount++
		q.LastRun = &domain.RunRecord{
			At:       now,
			Version:  state.Version,
			Reason:   "rollback-retag",
			HitCount: len(res.Tags),
			Tags:     res.Tags,
		}
		retagged = append(retagged, *q)
		touched = true
	}
	if !touched {
		return nil, nil
	}
	if err := r.store.SaveQueries(queries); err != nil {
		return nil, err
	}
	return retagged, nil
}

// Get fetches one registered query.
func (r *Registry) Get(id string) (*domain.RegisteredQuery, error) {
	queries, err := r.store.LoadQueries()
	if err != nil {
		return nil, err
	}
	for i := range queries {
		if queries[i].ID == id {
			return &queries[i], nil
		}
	}
	return nil, fmt.Errorf("query %s: %w", id, store.ErrNotFound)
}
