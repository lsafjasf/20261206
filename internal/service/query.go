package service

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"spreadsheetaudit/internal/archive"
	"spreadsheetaudit/internal/engine"
	"spreadsheetaudit/internal/model"
)

type QueryRequest struct {
	Question  string `json:"question"`
	Target    string `json:"target"`
	VersionID string `json:"versionId,omitempty"`
	LeaseID   string `json:"leaseId,omitempty"`
	Owner     string `json:"owner,omitempty"`
}

type QueryResponse struct {
	archive.QueryRecord
	ReplayURL string `json:"replayUrl"`
}

func (s *Service) Query(workbookID string, req QueryRequest) (*QueryResponse, *Error) {
	if strings.TrimSpace(req.Target) == "" {
		return nil, badRequest("query target is required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	workbook, ok := s.workbooks[workbookID]
	if !ok {
		return nil, notFound("workbook %s not found", workbookID)
	}
	versionID := req.VersionID
	if versionID == "" {
		versionID = workbook.Current
	}
	version, ok := workbook.Versions[versionID]
	if !ok {
		return nil, notFound("version %s not found in workbook %s", versionID, workbookID)
	}
	now := s.now().UTC()
	var lease archive.Lease
	if req.LeaseID != "" {
		lease, ok = s.getLease(req.LeaseID)
		if !ok {
			return nil, notFound("lease %s not found", req.LeaseID)
		}
		if lease.WorkbookID != workbookID || lease.VersionID != versionID {
			return nil, conflict("lease %s covers %s/%s, not %s/%s", lease.ID, lease.WorkbookID, lease.VersionID, workbookID, versionID)
		}
		if req.Owner != "" && lease.Owner != req.Owner {
			return nil, conflict("lease %s is owned by %s, not %s", lease.ID, lease.Owner, req.Owner)
		}
		if err := archive.ValidateLeaseAt(lease, now); err != nil {
			return nil, apiError(410, "lease_expired", "%v", err)
		}
	} else {
		owner := req.Owner
		if owner == "" {
			owner = "query-client"
		}
		lease = s.leaseForVersionAt(workbookID, versionID, owner, now)
	}
	if err := model.ValidateSources(version.Sources); err != nil {
		return nil, unprocessable("invalid source provenance: %v", err)
	}
	checks := archive.VerifySources(version.Data, version.Sources)
	if !archive.SourcesOK(checks) {
		return nil, unprocessable("source provenance is incomplete: %+v", checks)
	}
	hash := model.SnapshotHash(version.Data, version.Sources)
	if hash != version.SnapshotHash {
		return nil, unprocessable("snapshot hash mismatch for %s: got %s want %s", version.ID, hash, version.SnapshotHash)
	}
	eval, err := engine.EvaluateTarget(version, req.Target)
	if err != nil {
		return nil, unprocessable("%v", err)
	}
	var parent *model.Version
	var parentSnapshot *model.Data
	if version.ParentID != "" {
		parent = workbook.Versions[version.ParentID]
		if parent != nil {
			snapshot := parent.Data.Clone()
			parentSnapshot = &snapshot
		}
	}
	diff := model.DiffData(parent, version)
	record := &archive.QueryRecord{
		QueryID: "q-" + randomID(12), Question: req.Question,
		WorkbookID: workbookID, WorkbookName: workbook.Name,
		VersionID: version.ID, VersionSequence: version.Sequence,
		ParentVersionID: version.ParentID, SnapshotHash: version.SnapshotHash,
		Target: eval.Target, TargetKind: eval.TargetKind,
		Formula: eval.Formula, Expanded: eval.Expanded, Answer: eval.Answer,
		Rows: eval.Rows, FormulaRefs: eval.FormulaRefs,
		CalcPath: eval.CalcPath, Steps: eval.Steps,
		Snapshot: version.Data.Clone(), ParentSnapshot: parentSnapshot,
		Sources:    append([]model.Source(nil), version.Sources...),
		Provenance: checks, Lease: lease, LeaseCheck: archive.ValidAt(lease, now),
		Diff: diff, FormulaDiff: diff.FormulaChanges(),
		CreatedAt: now, Replayable: true, ArchiveVersion: archive.ArchiveVersion,
	}
	path, err := s.store.Save(record)
	if err != nil {
		return nil, internalError("archive query: %v", err)
	}
	record.ArchivePath = path
	return &QueryResponse{
		QueryRecord: *record,
		ReplayURL:   "/api/replay?queryId=" + record.QueryID,
	}, nil
}

func (s *Service) ReplayByID(queryID string) (*archive.ReplayResult, *Error) {
	record, err := s.store.Load(queryID)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, notFound("query archive %s not found", queryID)
		}
		return nil, badRequest("load query archive: %v", err)
	}
	return s.ReplayRecord(record)
}

func (s *Service) ReplayRecord(record *archive.QueryRecord) (*archive.ReplayResult, *Error) {
	if record == nil || record.QueryID == "" {
		return nil, badRequest("query record with queryId is required")
	}
	result := archive.Replay(record)
	if !result.OK {
		return result, unprocessable("replay checks failed for query %s", record.QueryID)
	}
	return result, nil
}

func (s *Service) LoadArchive(queryID string) (*archive.QueryRecord, *Error) {
	record, err := s.store.Load(queryID)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, notFound("query archive %s not found", queryID)
		}
		return nil, badRequest("load query archive: %v", err)
	}
	return record, nil
}

func (s *Service) ListArchive() ([]archive.StoredRecord, *Error) {
	list, err := s.store.List()
	if err != nil {
		return nil, internalError("list query archive: %v", err)
	}
	return list, nil
}

func (s *Service) ArchivePath(queryID string) string {
	return fmt.Sprintf("%s/%s.json", s.store.Dir, queryID)
}
