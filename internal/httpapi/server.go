// Package httpapi exposes the slide Q&A engine over HTTP using only the
// standard library.
package httpapi

import (
	"net/http"
	"os"

	"slideqa/internal/deck"
	"slideqa/internal/index"
	"slideqa/internal/qa"
	"slideqa/internal/relocate"
	"slideqa/internal/store"
)

// Server bundles the service dependencies.
type Server struct {
	registry  *deck.Registry
	index     *index.Index
	engine    *qa.Engine
	relocator *relocate.Relocator
	store     *store.Store
}

// NewServer constructs the API server.
func NewServer(
	registry *deck.Registry,
	evidenceIndex *index.Index,
	engine *qa.Engine,
	relocator *relocate.Relocator,
	snapshotStore *store.Store,
) *Server {
	return &Server{
		registry:  registry,
		index:     evidenceIndex,
		engine:    engine,
		relocator: relocator,
		store:     snapshotStore,
	}
}

// Register mounts every route on the given mux.
func (s *Server) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /healthz", s.handleHealth)
	mux.HandleFunc("GET /v1/decks", s.handleDecks)
	mux.HandleFunc("POST /v1/ask", s.handleAsk)
	mux.HandleFunc("GET /v1/snapshots", s.handleListSnapshots)
	mux.HandleFunc("GET /v1/snapshots/{id}", s.handleGetSnapshot)
	mux.HandleFunc("POST /v1/relocate", s.handleRelocate)
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleDecks(w http.ResponseWriter, _ *http.Request) {
	type deckInfo struct {
		DeckID   string   `json:"deckId"`
		Versions []string `json:"versions"`
	}
	var infos []deckInfo
	for _, id := range s.registry.DeckIDs() {
		infos = append(infos, deckInfo{DeckID: id, Versions: s.registry.Versions(id)})
	}
	writeJSON(w, http.StatusOK, map[string]any{"decks": infos})
}

func (s *Server) handleAsk(w http.ResponseWriter, r *http.Request) {
	var req qa.AskRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	resp, err := s.engine.Ask(req)
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	resp.SnapshotID = s.store.NextID()

	record, err := s.store.Save(resp.SnapshotID, resp)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	_ = record
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleListSnapshots(w http.ResponseWriter, _ *http.Request) {
	records, err := s.store.List()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	type item struct {
		SnapshotID string `json:"snapshotId"`
		SavedAt    string `json:"savedAt"`
	}
	items := make([]item, 0, len(records))
	for _, rec := range records {
		items = append(items, item{SnapshotID: rec.SnapshotID, SavedAt: rec.SavedAt})
	}
	writeJSON(w, http.StatusOK, map[string]any{"snapshots": items})
}

func (s *Server) handleGetSnapshot(w http.ResponseWriter, r *http.Request) {
	record, err := s.store.Get(r.PathValue("id"))
	if err != nil {
		status := http.StatusInternalServerError
		if os.IsNotExist(err) {
			status = http.StatusNotFound
		}
		writeError(w, status, err)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(record.Payload)
}

func (s *Server) handleRelocate(w http.ResponseWriter, r *http.Request) {
	var req relocate.Request
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	result, err := s.relocator.Relocate(req)
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}
