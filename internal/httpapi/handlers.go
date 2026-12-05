package httpapi

import (
	"errors"
	"net/http"
	"strings"

	"rewriteguard/internal/domain"
	"rewriteguard/internal/service"
)

func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status": "ok", "service": "rewriteguard",
	})
}

func (s *Server) mockQueries(w http.ResponseWriter, _ *http.Request) {
	queries := s.service.MockQueries()
	writeJSON(w, http.StatusOK, map[string]any{
		"queries": queries, "count": len(queries), "source": "local-mock",
	})
}

func (s *Server) mockQuery(w http.ResponseWriter, r *http.Request) {
	q, err := s.service.MockQuery(strings.TrimSpace(r.PathValue("id")))
	if err != nil {
		s.writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, q)
}

type createSnapshotRequest struct {
	MockID string `json:"mock_id"`
}

func (s *Server) createSnapshot(w http.ResponseWriter, r *http.Request) {
	var req createSnapshotRequest
	if err := decodeJSON(r, &req); err != nil {
		s.writeError(w, wrapInvalid(err))
		return
	}
	record, err := s.service.CreateSnapshot(req.MockID)
	if err != nil {
		s.writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, record)
}

func (s *Server) snapshots(w http.ResponseWriter, _ *http.Request) {
	records, err := s.service.Snapshots()
	if err != nil {
		s.writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"snapshots": records})
}

type snapshotView struct {
	Snapshot      domain.SnapshotRecord `json:"snapshot"`
	ArchiveRecord *domain.ArchiveRecord `json:"archive_record,omitempty"`
	Recall        *domain.RecallGroup   `json:"recall,omitempty"`
	Selections    []domain.Selection    `json:"selections,omitempty"`
}

func (s *Server) snapshot(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	record, err := s.service.Snapshot(id)
	if err != nil {
		s.writeError(w, err)
		return
	}
	view := snapshotView{Snapshot: record}
	if group, err := s.service.Recall(id); err == nil {
		view.Recall = &group
	}
	if doc, err := s.service.Archive(); err == nil {
		for i := range doc.RewriteRecords {
			if doc.RewriteRecords[i].SnapshotID == id {
				rec := doc.RewriteRecords[i]
				view.ArchiveRecord = &rec
				break
			}
		}
		for _, sel := range doc.Selections {
			if sel.SnapshotID == id {
				view.Selections = append(view.Selections, sel)
			}
		}
	}
	writeJSON(w, http.StatusOK, view)
}

type queryRequest struct {
	SnapshotID string   `json:"snapshot_id"`
	Sources    []string `json:"sources"`
	Limit      int      `json:"limit"`
}

func (s *Server) querySnapshot(w http.ResponseWriter, r *http.Request) {
	var req queryRequest
	if err := decodeJSON(r, &req); err != nil {
		s.writeError(w, wrapInvalid(err))
		return
	}
	group, err := s.service.Query(strings.TrimSpace(r.PathValue("id")),
		service.QueryRequest{Sources: req.Sources, Limit: req.Limit})
	if err != nil {
		s.writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, group)
}

func (s *Server) queryByBody(w http.ResponseWriter, r *http.Request) {
	var req queryRequest
	if err := decodeJSON(r, &req); err != nil {
		s.writeError(w, wrapInvalid(err))
		return
	}
	if strings.TrimSpace(req.SnapshotID) == "" {
		s.writeError(w, wrapInvalid(errors.New("snapshot_id is required")))
		return
	}
	group, err := s.service.Query(req.SnapshotID,
		service.QueryRequest{Sources: req.Sources, Limit: req.Limit})
	if err != nil {
		s.writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, group)
}

func (s *Server) recallSnapshot(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	group, err := s.service.Recall(id)
	if err == nil {
		writeJSON(w, http.StatusOK, group)
		return
	}
	if errors.Is(err, service.ErrNotFound) {
		record, snapErr := s.service.Snapshot(id)
		if snapErr == nil && record.Status == domain.SnapshotStopped {
			s.writeError(w, &service.StoppedError{
				SnapshotID:    record.Snapshot.ID,
				Invalidations: domain.Invalidations(record.Rewrites),
			})
			return
		}
	}
	s.writeError(w, err)
}

func (s *Server) selectRewrite(w http.ResponseWriter, r *http.Request) {
	var req service.SelectionRequest
	if err := decodeJSON(r, &req); err != nil {
		s.writeError(w, wrapInvalid(err))
		return
	}
	selection, doc, err := s.service.Select(strings.TrimSpace(r.PathValue("id")), req)
	if err != nil {
		s.writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"selection": selection, "archive": doc,
	})
}

func (s *Server) archive(w http.ResponseWriter, _ *http.Request) {
	doc, err := s.service.Archive()
	if err != nil {
		s.writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, doc)
}

func (s *Server) verifyArchive(w http.ResponseWriter, _ *http.Request) {
	verification, err := s.service.VerifyArchive()
	if err != nil {
		s.writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, verification)
}

func wrapInvalid(err error) error {
	return errors.Join(service.ErrInvalidRequest, err)
}
