package board

import (
	"fmt"
	"time"
)

// WithdrawResult reports which ranking scopes were recomputed after
// a sample withdrawal.
type WithdrawResult struct {
	SampleID         string   `json:"sample_id"`
	RecomputedScopes []string `json:"recomputed_scopes"` // "evalVersion|policy"
	SnapshotIDs      []string `json:"snapshot_ids"`
}

// WithdrawSample marks a sample withdrawn and recomputes only the
// rankings for scopes (eval version + refusal policy) that actually
// reference the sample. Unaffected scopes keep their last snapshot.
func (s *Store) WithdrawSample(fs *FileStore, sampleID string, now time.Time) (WithdrawResult, error) {
	res := WithdrawResult{SampleID: sampleID}
	sm, ok := s.Samples[sampleID]
	if !ok {
		return res, fmt.Errorf("unknown sample %q", sampleID)
	}
	sm.Withdrawn = true
	s.Samples[sampleID] = sm

	type scope struct {
		version string
		policy  RefusalPolicy
	}
	affected := map[scope]bool{}
	for _, r := range s.Records {
		if r.SampleID == sampleID {
			affected[scope{r.EvalVersion, r.RefusalPolicy}] = true
		}
	}

	i := 0
	for sc := range affected {
		i++
		ranking := s.Rank(sc.version, sc.policy)
		snap := Snapshot{
			ID:            fmt.Sprintf("snap-%d-%d", now.UnixNano(), i),
			CreatedAt:     now,
			Reason:        "withdrawal:" + sampleID,
			EvalVersion:   sc.version,
			RefusalPolicy: sc.policy,
			Ranking:       ranking,
		}
		if err := fs.SaveSnapshot(snap); err != nil {
			return res, err
		}
		res.RecomputedScopes = append(res.RecomputedScopes, fmt.Sprintf("%s|%s", sc.version, sc.policy))
		res.SnapshotIDs = append(res.SnapshotIDs, snap.ID)
	}
	return res, nil
}
