package migrate

import (
	"fmt"

	"vectormigrate/internal/index"
	"vectormigrate/internal/vector"
)

func (o *Orchestrator) idxForVersionLocked(v index.Version) *index.Index {
	if v == index.V2 {
		return o.newIdx
	}
	return o.oldIdx
}

// EvaluateQuery evaluates one request against the single active index
// version. The returned result always carries the active index's source
// snapshot binding; dimension mismatches are reported as OK=false rather
// than routing to the other version.
func (o *Orchestrator) EvaluateQuery(req QueryRequest) *QueryResult {
	o.mu.Lock()
	defer o.mu.Unlock()

	result := &QueryResult{TopK: req.TopK, Repetitions: req.Repetitions, At: o.clock.Now()}
	if result.TopK <= 0 {
		result.TopK = 5
	}
	if result.Repetitions <= 0 {
		result.Repetitions = 1
	}

	var query vector.Vector
	if req.QueryID != "" {
		spec, ok := o.mock.Query(req.QueryID)
		if !ok {
			return o.invalidQueryLocked(result, fmt.Sprintf("unknown queryId %q", req.QueryID))
		}
		query = vector.Vector(append([]float64(nil), spec.Values...))
		result.QueryID = spec.ID
		result.Kind = spec.Kind
	} else if len(req.Values) > 0 {
		query = vector.Vector(append([]float64(nil), req.Values...))
	} else {
		return o.invalidQueryLocked(result, "query requires queryId or non-empty values")
	}
	result.RequestedDim = query.Dim()

	table := o.router.Current()
	idx := o.idxForVersionLocked(table.ActiveVersion)
	result.Phase = table.Phase
	result.ActiveVersion = table.ActiveVersion
	result.ActiveIndex = idx.Name
	result.SourceSnapshot = idx.Binding
	result.SnapshotBound = idx.Binding.ID != "" && idx.Binding.FileSHA256 != ""
	result.Latency.ShardFanout = len(idx.ShardIDs())
	result.Latency.ScannedVectors = idx.VectorCount()
	result.Latency.Repetitions = result.Repetitions
	seed := seedForQuery(o.cfg.Seed, req, 0)
	result.Latency.Seed = seed

	if query.Dim() != idx.Dim {
		result.OK = false
		result.ErrorCode = "dimension_mismatch"
		result.Error = fmt.Sprintf(
			"query dim %d does not match active %s (%s) dim %d; the query stays on the single active version and is never served by the other index",
			query.Dim(), idx.Name, table.ActiveVersion, idx.Dim)
		return result
	}

	matches, err := idx.Search(query, result.TopK)
	if err != nil {
		result.OK = false
		result.ErrorCode = "dimension_mismatch"
		result.Error = err.Error()
		return result
	}
	result.Matches = matches
	result.OK = true

	rng := vector.NewRNG(seed)
	simulated := make([]float64, 0, result.Repetitions)
	for i := 0; i < result.Repetitions; i++ {
		simulated = append(simulated, simulatedQueryMS(rng, table.ActiveVersion, idx.Dim, idx.VectorCount(), len(idx.ShardIDs())))
	}
	measuredMedian, measured := measureSearch(result.Repetitions, func() error {
		_, searchErr := idx.Search(query, result.TopK)
		return searchErr
	})
	result.Latency.SimulatedSamplesMS = simulated
	result.Latency.MeasuredSamplesMS = measured
	result.Latency.SimulatedMedianMS = vector.Percentile(simulated, 50)
	result.Latency.MeasuredMedianMS = measuredMedian
	result.Latency.P50MS = vector.Percentile(simulated, 50)
	result.Latency.P95MS = vector.Percentile(simulated, 95)
	result.Latency.P99MS = vector.Percentile(simulated, 99)
	result.Latency.MeanSimulatedMS = vector.Mean(simulated)
	return result
}

func (o *Orchestrator) invalidQueryLocked(result *QueryResult, message string) *QueryResult {
	table := o.router.Current()
	idx := o.idxForVersionLocked(table.ActiveVersion)
	result.OK = false
	result.ErrorCode = "invalid_request"
	result.Error = message
	result.Phase = table.Phase
	result.ActiveVersion = table.ActiveVersion
	result.ActiveIndex = idx.Name
	result.SourceSnapshot = idx.Binding
	result.SnapshotBound = idx.Binding.ID != ""
	return result
}

// RunWorkload evaluates the given queries (or the full mock workload) against
// the current active version, aggregates latency and persists the report.
func (o *Orchestrator) RunWorkload(req WorkloadRequest) (*LatencyReport, error) {
	requests := req.Queries
	if len(requests) == 0 {
		reps := req.Repetitions
		if reps <= 0 {
			reps = 20
		}
		requests = make([]QueryRequest, 0, len(o.mock.Queries))
		for i, q := range o.mock.Queries {
			requests = append(requests, QueryRequest{
				QueryID:     q.ID,
				Repetitions: reps,
				Seed:        req.Seed + int64(i+1)*97,
				TopK:        3,
			})
		}
	}

	report := &LatencyReport{
		RunID:       o.CurrentRunID(),
		GeneratedAt: o.clock.Now(),
		Seed:        req.Seed,
		Repetitions: req.Repetitions,
	}
	var successful []QueryResult
	for _, qr := range requests {
		res := o.EvaluateQuery(qr)
		if res.OK {
			report.Results = append(report.Results, *res)
			successful = append(successful, *res)
		} else {
			report.Rejected = append(report.Rejected, *res)
		}
	}
	if len(successful) > 0 {
		report.Groups = append(report.Groups, buildLatencyGroup(successful[0].Phase, successful[0].ActiveVersion, successful))
	}
	if err := o.store.Write(ArtifactLatency, report); err != nil {
		return nil, err
	}
	artifact := QueryArtifact{RunID: report.RunID, GeneratedAt: report.GeneratedAt, Results: report.Results, Rejected: report.Rejected}
	if err := o.store.Write(ArtifactQueryResults, artifact); err != nil {
		return nil, err
	}
	return report, nil
}
