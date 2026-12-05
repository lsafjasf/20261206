// Package server exposes the OCR uncertainty pipeline over HTTP using
// only the standard library.
package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"ocrsvc/internal/model"
	"ocrsvc/internal/ocr"
	"ocrsvc/internal/store"
)

// Server wires the store and recognition engines to HTTP handlers.
type Server struct {
	st      *store.Store
	engine  ocr.Engine // current engine for new batches
	upgrade ocr.Engine // newer engine used by re-recognition
	mux     *http.ServeMux
}

// New builds a Server. engine recognizes new batches, upgrade is used
// for re-recognition of already stored documents.
func New(st *store.Store, engine, upgrade ocr.Engine) *Server {
	s := &Server{st: st, engine: engine, upgrade: upgrade, mux: http.NewServeMux()}
	s.mux.HandleFunc("POST /api/batches", s.handleBatch)
	s.mux.HandleFunc("GET /api/documents", s.handleList)
	s.mux.HandleFunc("GET /api/documents/{id}", s.handleGet)
	s.mux.HandleFunc("GET /api/documents/{id}/snapshot", s.handleSnapshot)
	s.mux.HandleFunc("GET /api/documents/{id}/history", s.handleHistory)
	s.mux.HandleFunc("POST /api/documents/{id}/corrections", s.handleCorrect)
	s.mux.HandleFunc("POST /api/documents/{id}/rerecognize", s.handleRerecognize)
	s.mux.HandleFunc("POST /api/documents/{id}/deliver", s.handleDeliver)
	return s
}

// ServeHTTP implements http.Handler.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mux.ServeHTTP(w, r)
}

// user resolves the caller from mock auth headers.
func user(r *http.Request) store.User {
	return store.User{
		Name: r.Header.Get("X-User-Name"),
		Role: store.Role(r.Header.Get("X-User-Role")),
	}
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, err error) {
	code := http.StatusBadRequest
	if errors.Is(err, store.ErrForbidden) {
		code = http.StatusForbidden
	}
	writeJSON(w, code, map[string]string{"error": err.Error()})
}

// threshold reads ?threshold= with a default of 0.8.
func threshold(r *http.Request) float64 {
	if v := r.URL.Query().Get("threshold"); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			return f
		}
	}
	return 0.8
}

// Highlight is one low-confidence region in a result snapshot.
type Highlight struct {
	BlockID             string          `json:"blockId"`
	Kind                model.BlockKind `json:"kind"`
	Box                 model.Box       `json:"box"`
	EffectiveConfidence float64         `json:"effectiveConfidence"`
	Text                string          `json:"text"`
}

func blockText(b model.Block) string {
	out := ""
	for _, l := range b.Lines {
		for _, c := range l.Chars {
			out += c.Text
		}
	}
	return out
}

// snapshotOf builds the per-document snapshot with highlighted
// low-confidence regions.
func snapshotOf(d *model.Document, th float64) map[string]any {
	var hl []Highlight
	for _, b := range d.LowConfidenceRegions(th) {
		hl = append(hl, Highlight{
			BlockID:             b.ID,
			Kind:                b.Kind,
			Box:                 b.Box,
			EffectiveConfidence: b.EffectiveConfidence,
			Text:                blockText(b),
		})
	}
	return map[string]any{
		"id":                d.ID,
		"name":              d.Name,
		"status":            d.Status,
		"version":           d.Version,
		"recognizerVersion": d.RecognizerVersion,
		"threshold":         th,
		"highlights":        hl,
	}
}

// batchRequest names the mock sample images to recognize in one batch.
type batchRequest struct {
	Samples []string `json:"samples"`
}

// handleBatch recognizes a batch of samples and returns a snapshot per
// document with low-confidence regions highlighted.
func (s *Server) handleBatch(w http.ResponseWriter, r *http.Request) {
	u := user(r)
	if !u.Can(store.ActionRerecognize) && !u.Can(store.ActionCorrect) {
		writeErr(w, store.ErrForbidden)
		return
	}
	var req batchRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, err)
		return
	}
	th := threshold(r)
	var docs []map[string]any
	for _, sample := range req.Samples {
		doc, err := s.engine.Recognize(sample)
		if err != nil {
			writeErr(w, err)
			return
		}
		doc.RecognizerVersion = s.engine.Version()
		s.st.Put(doc)
		docs = append(docs, snapshotOf(doc, th))
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"engine":    s.engine.Version(),
		"documents": docs,
	})
}

func (s *Server) handleList(w http.ResponseWriter, r *http.Request) {
	docs, err := s.st.List(user(r))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, docs)
}

func (s *Server) handleGet(w http.ResponseWriter, r *http.Request) {
	doc, err := s.st.Get(user(r), r.PathValue("id"))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, doc)
}

// handleSnapshot returns the result snapshot for one document with
// low-confidence regions highlighted.
func (s *Server) handleSnapshot(w http.ResponseWriter, r *http.Request) {
	doc, err := s.st.Get(user(r), r.PathValue("id"))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, snapshotOf(doc, threshold(r)))
}

func (s *Server) handleHistory(w http.ResponseWriter, r *http.Request) {
	hist, err := s.st.History(user(r), r.PathValue("id"))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, hist)
}

// handleCorrect validates and records a human correction.
func (s *Server) handleCorrect(w http.ResponseWriter, r *http.Request) {
	var c store.Correction
	if err := json.NewDecoder(r.Body).Decode(&c); err != nil {
		writeErr(w, err)
		return
	}
	c.DocID = r.PathValue("id")
	saved, err := s.st.Correct(user(r), c)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

// handleRerecognize merges a fresh recognition into the document,
// updating only unconfirmed characters.
func (s *Server) handleRerecognize(w http.ResponseWriter, r *http.Request) {
	updated, preserved, err := s.st.ReRecognize(user(r), r.PathValue("id"), s.upgrade)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"updated":   updated,
		"preserved": preserved,
		"engine":    s.upgrade.Version(),
	})
}

// handleDeliver writes the validated result to a JSON file.
func (s *Server) handleDeliver(w http.ResponseWriter, r *http.Request) {
	path, err := s.st.Deliver(user(r), r.PathValue("id"))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"delivered": path})
}
