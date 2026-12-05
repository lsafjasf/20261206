package server

import (
	"net/http"

	"github.com/lsafjasf/20261206/internal/auth"
	"github.com/lsafjasf/20261206/internal/model"
)

func (s *Server) handleDocument(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireUser(w, r); !ok {
		return
	}
	writeJSON(w, http.StatusOK, s.store.GetDocument())
}

func (s *Server) handleListVersions(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	versions := s.store.ListVersions()
	visible := make([]model.Version, 0, len(versions))
	for _, v := range versions {
		if s.dir.Authorize(user, auth.ActionView, v.Kind) == nil {
			visible = append(visible, v)
		}
	}
	writeJSON(w, http.StatusOK, visible)
}

func (s *Server) handleGetVersion(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	versionID := r.PathValue("id")
	if !s.authorize(w, user, auth.ActionView, versionID) {
		return
	}
	v, _ := s.store.GetVersion(versionID)
	writeJSON(w, http.StatusOK, v)
}

func (s *Server) handleListAnnotations(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireUser(w, r); !ok {
		return
	}
	writeJSON(w, http.StatusOK, s.store.ListAnnotations())
}

func (s *Server) handleGetAnnotation(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireUser(w, r); !ok {
		return
	}
	id := r.PathValue("id")
	ann, ok := s.store.GetAnnotation(id)
	if !ok {
		writeError(w, http.StatusNotFound, "批注不存在: "+id)
		return
	}
	writeJSON(w, http.StatusOK, ann)
}

// handleCompare returns the side-by-side view of every annotation's
// old location against its current paragraph in the requested version.
func (s *Server) handleCompare(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	versionID := r.PathValue("versionID")
	if !s.authorize(w, user, auth.ActionView, versionID) {
		return
	}

	rows := make([]model.SideBySideRow, 0)
	for _, ann := range s.store.ListAnnotations() {
		row := model.SideBySideRow{
			AnnotationID: ann.ID,
			Author:       ann.Author,
			Content:      ann.Content,
			Status:       ann.Status,
			Conflict:     ann.Conflict,
			OldVersion:   ann.Origin,
			Candidates:   ann.Candidates,
		}
		if para, _, found := s.store.FindParagraph(ann.Origin.VersionID, ann.Origin.ParagraphID); found {
			row.OldText = para.Text
		}
		if ann.Current.VersionID == versionID {
			if para, page, found := s.store.FindParagraph(ann.Current.VersionID, ann.Current.ParagraphID); found {
				loc := ann.Current
				row.NewVersion = &loc
				row.NewText = para.Text
				_ = page
			}
		} else if para, page, found := s.findInVersion(versionID, ann); found {
			loc := model.Location{
				VersionID:       versionID,
				Page:            page,
				ParagraphID:     para.ID,
				ParagraphNumber: para.Number,
			}
			row.NewVersion = &loc
			row.NewText = para.Text
		}
		rows = append(rows, row)
	}
	writeJSON(w, http.StatusOK, rows)
}

// findInVersion resolves an annotation inside a version it has not been
// relocated to yet, using the origin paragraph's text hash.
func (s *Server) findInVersion(versionID string, ann model.Annotation) (model.Paragraph, int, bool) {
	originPara, _, ok := s.store.FindParagraph(ann.Origin.VersionID, ann.Origin.ParagraphID)
	if !ok {
		return model.Paragraph{}, 0, false
	}
	v, ok := s.store.GetVersion(versionID)
	if !ok {
		return model.Paragraph{}, 0, false
	}
	for _, p := range v.Pages {
		for _, para := range p.Paragraphs {
			if para.TextHash == originPara.TextHash {
				return para, p.Number, true
			}
		}
	}
	return model.Paragraph{}, 0, false
}
