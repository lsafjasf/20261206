package api

import (
	"net/http"
	"strconv"

	"termsvc/internal/domain"
)

func (s *Server) registerQuery(w http.ResponseWriter, r *http.Request) {
	var req struct {
		LanguagePair string `json:"languagePair"`
		Domain       string `json:"domain"`
		Region       string `json:"region"`
		Text         string `json:"text"`
	}
	if err := decode(r, &req); err != nil {
		writeError(w, err)
		return
	}
	state, err := s.Dict.GetMapping(req.LanguagePair, req.Domain)
	if err != nil {
		writeError(w, err)
		return
	}
	q, err := s.Registry.Register(state, req.Text, req.Region)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, q)
}

func (s *Server) listQueries(w http.ResponseWriter, r *http.Request) {
	queries, err := s.Registry.List(r.URL.Query().Get("languagePair"), r.URL.Query().Get("domain"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, queries)
}

func (s *Server) getQuery(w http.ResponseWriter, r *http.Request) {
	q, err := s.Registry.Get(r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, q)
}

func (s *Server) recall(w http.ResponseWriter, r *http.Request) {
	var req struct {
		LanguagePair string `json:"languagePair"`
		Domain       string `json:"domain"`
		Region       string `json:"region"`
		Text         string `json:"text"`
	}
	if err := decode(r, &req); err != nil {
		writeError(w, err)
		return
	}
	state, err := s.Dict.GetMapping(req.LanguagePair, req.Domain)
	if err != nil {
		writeError(w, err)
		return
	}
	result := s.Engine.Expand(state, req.Text, req.Region)
	writeJSON(w, http.StatusOK, map[string]any{
		"query":          req.Text,
		"region":         req.Region,
		"result":         result,
		"mappingVersion": state.Version,
	})
}

func (s *Server) audits(w http.ResponseWriter, _ *http.Request) {
	audits, err := s.Dict.AuditTrail()
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, audits)
}

func (s *Server) listParagraphs(w http.ResponseWriter, r *http.Request) {
	paragraphs, err := s.Store.LoadParagraphs()
	if err != nil {
		writeError(w, err)
		return
	}
	filtered := make([]domain.Paragraph, 0)
	lp, dom := r.URL.Query().Get("languagePair"), r.URL.Query().Get("domain")
	for _, p := range paragraphs {
		if (lp == "" || p.LanguagePair == lp) && (dom == "" || p.Domain == dom) {
			filtered = append(filtered, p)
		}
	}
	writeJSON(w, http.StatusOK, filtered)
}

func (s *Server) addParagraph(w http.ResponseWriter, r *http.Request) {
	var p domain.Paragraph
	if err := decode(r, &p); err != nil {
		writeError(w, err)
		return
	}
	paragraphs, err := s.Store.LoadParagraphs()
	if err != nil {
		writeError(w, err)
		return
	}
	if p.ID == "" {
		p.ID = idFor("p", len(paragraphs)+1)
	}
	paragraphs = append(paragraphs, p)
	if err := s.Store.SaveParagraphs(paragraphs); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, p)
}

func (s *Server) regionalEntries(w http.ResponseWriter, _ *http.Request) {
	if s.Regions == nil {
		writeJSON(w, http.StatusOK, []any{})
		return
	}
	writeJSON(w, http.StatusOK, s.Regions.Entries())
}

func idFor(prefix string, n int) string {
	return prefix + "-" + strconv.Itoa(n)
}
