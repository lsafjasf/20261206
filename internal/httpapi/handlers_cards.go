package httpapi

import (
	"net/http"

	"datacard/internal/datacard"
)

type rebuildRequest struct {
	Actor string `json:"actor"`
}

func (s *Server) handleListCards(w http.ResponseWriter, r *http.Request) {
	datasetName := r.URL.Query().Get("dataset")
	cards := s.service.Cards(datasetName)
	writeJSON(w, http.StatusOK, map[string]any{"cards": cards, "count": len(cards)})
}

func (s *Server) handleGetCard(w http.ResponseWriter, r *http.Request) {
	card, err := s.service.Card(pathValue(r, "dataset"), pathValue(r, "version"))
	if err != nil {
		writeAPIError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, card)
}

func (s *Server) handleRebuildCard(w http.ResponseWriter, r *http.Request) {
	var request rebuildRequest
	if r.ContentLength != 0 {
		if err := decodeJSON(w, r, &request); err != nil {
			writeAPIError(w, err)
			return
		}
	}
	card, event, err := s.service.RebuildCard(
		pathValue(r, "dataset"), pathValue(r, "version"), request.Actor)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"card": card, "event": event})
}

func (s *Server) handlePatchSegment(w http.ResponseWriter, r *http.Request) {
	var request datacard.SegmentPatchRequest
	if err := decodeJSON(w, r, &request); err != nil {
		writeAPIError(w, err)
		return
	}
	card, revision, err := s.service.PatchSegment(
		pathValue(r, "dataset"),
		pathValue(r, "version"),
		pathValue(r, "field"),
		pathValue(r, "segment"),
		request,
	)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"card": card, "revision": revision})
}

func (s *Server) handleListRevisions(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	revisions := s.service.Revisions(
		query.Get("dataset"), query.Get("version"), query.Get("field"))
	writeJSON(w, http.StatusOK, map[string]any{"revisions": revisions, "count": len(revisions)})
}
