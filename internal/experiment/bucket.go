package experiment

import (
	"errors"
	"fmt"
	"hash/fnv"
)

var (
	ErrExperimentStopped = errors.New("experiment is not running")
	ErrRetiredBucket     = errors.New("subject assignment belongs to a retired epoch and cannot be reused")
	ErrUnknownSubject    = errors.New("subject has no assignment in the current epoch")
)

// bucketHash is deterministic: same (epoch, experimentID, subjectID) always
// maps to the same bucket on every machine and process restart.
func bucketHash(epoch int, experimentID, subjectID string) uint32 {
	h := fnv.New32a()
	fmt.Fprintf(h, "%d|%s|%s", epoch, experimentID, subjectID)
	return h.Sum32()
}

// AssignBucket returns the group for a subject in the given epoch.
func AssignBucket(epoch int, experimentID, subjectID string) Group {
	if bucketHash(epoch, experimentID, subjectID)%2 == 0 {
		return GroupControl
	}
	return GroupTreatment
}

// LookupAssignment resolves a subject's group in the *current* epoch only.
// Assignments from a retired (pre-rollback) epoch are explicitly rejected so
// old buckets cannot be reused.
func (s *ExperimentState) LookupAssignment(subjectID string) (Group, error) {
	if s.Status != StatusRunning {
		return "", ErrExperimentStopped
	}
	// Reject any subject whose bucket belonged to a retired (pre-rollback)
	// epoch. This check runs before current-epoch lookup so old buckets can
	// never be reused even when the new epoch has no assignment yet.
	for _, retired := range s.Retired {
		if _, existed := retired.Groups[subjectID]; existed {
			return "", fmt.Errorf("%w: subject %q was assigned in retired epoch %d",
				ErrRetiredBucket, subjectID, retired.Epoch)
		}
	}
	if s.Current == nil {
		return "", ErrUnknownSubject
	}
	g, ok := s.Current.Groups[subjectID]
	if !ok {
		return "", fmt.Errorf("%w: %q", ErrUnknownSubject, subjectID)
	}
	return g, nil
}

// ensureAssignment lazily pins the deterministic bucket for a subject and
// records it in the current assignment document.
func (s *ExperimentState) ensureAssignment(subjectID string) Group {
	if s.Current == nil {
		s.Current = &AssignmentDoc{
			ExperimentID: s.Spec.ID,
			Epoch:        s.Epoch,
			Groups:       map[string]Group{},
		}
	}
	if g, ok := s.Current.Groups[subjectID]; ok {
		return g
	}
	g := AssignBucket(s.Epoch, s.Spec.ID, subjectID)
	s.Current.Groups[subjectID] = g
	return g
}

// groupCounts reports current sample sizes per group.
func (s *ExperimentState) groupCounts() (control, treatment int) {
	for _, o := range s.Observations {
		if o.Epoch != s.Epoch {
			continue
		}
		switch o.Group {
		case GroupControl:
			control++
		case GroupTreatment:
			treatment++
		}
	}
	return control, treatment
}
