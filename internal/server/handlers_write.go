package server

import (
	"net/http"
	"time"

	"github.com/lsafjasf/20261206/internal/auth"
	"github.com/lsafjasf/20261206/internal/model"
)

type relocateRequest struct {
	FromVersion string `json:"fromVersion"`
	ToVersion   string `json:"toVersion"`
}

func (s *Server) handleRelocate(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	var req relocateRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.FromVersion == "" || req.ToVersion == "" {
		writeError(w, http.StatusBadRequest, "fromVersion 和 toVersion 均必填")
		return
	}
	if !s.authorize(w, user, auth.ActionRelocate, req.ToVersion) {
		return
	}
	if !s.authorize(w, user, auth.ActionView, req.FromVersion) {
		return
	}

	doc := s.store.GetDocument()
	anns := make([]model.Annotation, 0)
	for _, ann := range s.store.ListAnnotations() {
		if ann.Origin.VersionID == req.FromVersion {
			anns = append(anns, ann)
		}
	}
	if len(anns) == 0 {
		writeError(w, http.StatusNotFound, "该来源版本下没有批注")
		return
	}

	batch := s.engine.Run(doc.ID, req.FromVersion, req.ToVersion, user, anns, time.Now().UTC())
	saved, err := s.store.SaveBatch(batch)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, saved)
}

func (s *Server) handleListBatches(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	// Batch history may reference scanned versions: coordinators only.
	doc := s.store.GetDocument()
	if v, exists := s.store.GetVersion(doc.Current); exists {
		if err := s.dir.Authorize(user, auth.ActionViewBatch, v.Kind); err != nil {
			writeError(w, http.StatusForbidden, err.Error())
			return
		}
	}
	writeJSON(w, http.StatusOK, s.store.ListBatches())
}

func (s *Server) handleGetBatch(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireUser(w, r); !ok {
		return
	}
	id := r.PathValue("id")
	batch, ok := s.store.GetBatch(id)
	if !ok {
		writeError(w, http.StatusNotFound, "批次不存在: "+id)
		return
	}
	writeJSON(w, http.StatusOK, batch)
}

func (s *Server) handleConfirm(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	var c model.Confirmation
	if !decodeJSON(w, r, &c) {
		return
	}
	if c.AnnotationID == "" || c.VersionID == "" || c.ParagraphID == "" {
		writeError(w, http.StatusBadRequest, "annotationId、versionId、paragraphId 均必填")
		return
	}
	c.Handler = user

	ann, exists := s.store.GetAnnotation(c.AnnotationID)
	if !exists {
		writeError(w, http.StatusNotFound, "批注不存在: "+c.AnnotationID)
		return
	}
	if ann.Status != model.StatusPending {
		writeError(w, http.StatusConflict, "该批注不处于待确认状态")
		return
	}
	if !s.authorize(w, user, auth.ActionConfirm, c.VersionID) {
		return
	}
	updated, err := s.store.Confirm(c)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, updated)
}
