package service

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"sync"
	"time"

	"spreadsheetaudit/internal/archive"
	"spreadsheetaudit/internal/model"
)

type Service struct {
	mu        sync.RWMutex
	workbooks map[string]*model.Workbook
	leases    map[string]archive.Lease
	store     *archive.Store
	now       func() time.Time
	leaseTTL  time.Duration
}

func New(archiveDir string) (*Service, error) {
	store, err := archive.NewStore(archiveDir)
	if err != nil {
		return nil, err
	}
	return &Service{
		workbooks: make(map[string]*model.Workbook),
		leases:    make(map[string]archive.Lease),
		store:     store,
		now:       time.Now,
		leaseTTL:  2 * time.Minute,
	}, nil
}

func (s *Service) SetClock(now func() time.Time) {
	s.now = now
}

func (s *Service) LeaseTTL() time.Duration { return s.leaseTTL }

func (s *Service) Store() *archive.Store { return s.store }

type Error struct {
	Status  int    `json:"status"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *Error) Error() string { return e.Message }

func apiError(status int, code, format string, args ...any) *Error {
	return &Error{Status: status, Code: code, Message: fmt.Sprintf(format, args...)}
}

func badRequest(format string, args ...any) *Error {
	return apiError(http.StatusBadRequest, "invalid_request", format, args...)
}

func notFound(format string, args ...any) *Error {
	return apiError(http.StatusNotFound, "not_found", format, args...)
}

func conflict(format string, args ...any) *Error {
	return apiError(http.StatusConflict, "conflict", format, args...)
}

func unprocessable(format string, args ...any) *Error {
	return apiError(http.StatusUnprocessableEntity, "snapshot_mismatch", format, args...)
}

func internalError(format string, args ...any) *Error {
	return apiError(http.StatusInternalServerError, "internal_error", format, args...)
}

type WorkbookSummary struct {
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	CreatedAt    time.Time `json:"createdAt"`
	Current      string    `json:"currentVersion"`
	SnapshotHash string    `json:"snapshotHash"`
	VersionCount int       `json:"versionCount"`
}

type VersionSummary struct {
	ID           string    `json:"id"`
	WorkbookID   string    `json:"workbookId"`
	Sequence     int       `json:"sequence"`
	ParentID     string    `json:"parentId,omitempty"`
	CreatedAt    time.Time `json:"createdAt"`
	Reason       string    `json:"reason,omitempty"`
	SnapshotHash string    `json:"snapshotHash"`
	CellCount    int       `json:"cellCount"`
	SourceCount  int       `json:"sourceCount"`
}

func summarizeVersion(version *model.Version) VersionSummary {
	return VersionSummary{
		ID: version.ID, WorkbookID: version.WorkbookID, Sequence: version.Sequence,
		ParentID: version.ParentID, CreatedAt: version.CreatedAt, Reason: version.Reason,
		SnapshotHash: version.SnapshotHash, CellCount: len(version.Data.Cells),
		SourceCount: len(version.Sources),
	}
}

func summarizeWorkbook(workbook *model.Workbook) WorkbookSummary {
	current := workbook.Versions[workbook.Current]
	summary := WorkbookSummary{
		ID: workbook.ID, Name: workbook.Name, CreatedAt: workbook.CreatedAt,
		Current: workbook.Current, VersionCount: len(workbook.Versions),
	}
	if current != nil {
		summary.SnapshotHash = current.SnapshotHash
	}
	return summary
}

type LeaseRequest struct {
	WorkbookID string `json:"workbookId"`
	VersionID  string `json:"versionId,omitempty"`
	Owner      string `json:"owner,omitempty"`
	Resource   string `json:"resource,omitempty"`
	TTLSeconds int    `json:"ttlSeconds,omitempty"`
}

func (s *Service) CreateLease(req LeaseRequest) (*archive.Lease, *Error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	workbook, ok := s.workbooks[req.WorkbookID]
	if !ok {
		return nil, notFound("workbook %s not found", req.WorkbookID)
	}
	versionID := req.VersionID
	if versionID == "" {
		versionID = workbook.Current
	}
	if _, ok := workbook.Versions[versionID]; !ok {
		return nil, notFound("version %s not found in workbook %s", versionID, req.WorkbookID)
	}
	owner := req.Owner
	if owner == "" {
		owner = "api-client"
	}
	resource := req.Resource
	if resource == "" {
		resource = fmt.Sprintf("workbook:%s/version:%s", req.WorkbookID, versionID)
	}
	ttl := s.leaseTTL
	if req.TTLSeconds > 0 {
		ttl = time.Duration(req.TTLSeconds) * time.Second
	}
	now := s.now().UTC()
	lease := archive.Lease{
		ID: "lease-" + randomID(8), WorkbookID: req.WorkbookID,
		VersionID: versionID, Owner: owner, Resource: resource,
		CreatedAt: now, ExpiresAt: now.Add(ttl),
	}
	s.leases[lease.ID] = lease
	return &lease, nil
}

func (s *Service) leaseForVersion(workbookID, versionID, owner string) archive.Lease {
	return s.leaseForVersionAt(workbookID, versionID, owner, s.now().UTC())
}

func (s *Service) leaseForVersionAt(workbookID, versionID, owner string, now time.Time) archive.Lease {
	lease := archive.Lease{
		ID: "lease-" + randomID(8), WorkbookID: workbookID,
		VersionID: versionID, Owner: owner,
		Resource:  fmt.Sprintf("workbook:%s/version:%s", workbookID, versionID),
		CreatedAt: now, ExpiresAt: now.Add(s.leaseTTL),
	}
	s.leases[lease.ID] = lease
	return lease
}

func (s *Service) getLease(id string) (archive.Lease, bool) {
	lease, ok := s.leases[id]
	return lease, ok
}

func (s *Service) ListWorkbooks() []WorkbookSummary {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]WorkbookSummary, 0, len(s.workbooks))
	for _, workbook := range s.workbooks {
		out = append(out, summarizeWorkbook(workbook))
	}
	return out
}

func (s *Service) GetWorkbook(id string) (*model.Workbook, *Error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	workbook, ok := s.workbooks[id]
	if !ok {
		return nil, notFound("workbook %s not found", id)
	}
	return cloneWorkbook(workbook), nil
}

func (s *Service) GetVersion(workbookID, versionID string) (*model.Version, *Error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	workbook, ok := s.workbooks[workbookID]
	if !ok {
		return nil, notFound("workbook %s not found", workbookID)
	}
	version, ok := workbook.Versions[versionID]
	if !ok {
		return nil, notFound("version %s not found", versionID)
	}
	return version.Clone(), nil
}

func cloneWorkbook(workbook *model.Workbook) *model.Workbook {
	out := &model.Workbook{
		ID: workbook.ID, Name: workbook.Name, Current: workbook.Current,
		CreatedAt: workbook.CreatedAt, Versions: make(map[string]*model.Version, len(workbook.Versions)),
	}
	for id, version := range workbook.Versions {
		out.Versions[id] = version.Clone()
	}
	return out
}

func randomID(bytes int) string {
	buf := make([]byte, bytes)
	if _, err := rand.Read(buf); err != nil {
		return fmt.Sprintf("fallback-%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(buf)
}
