package handoffapi

import (
	"encoding/json"
	"errors"
	"net/http"

	"handoffsvc/internal/handoff"
)

// Handler exposes the handoff service over a JSON HTTP API.
type Handler struct {
	svc *handoff.Service
}

// NewHandler wires the service into a stdlib ServeMux.
func NewHandler(svc *handoff.Service) http.Handler {
	h := &Handler{svc: svc}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /tasks", h.createTask)
	mux.HandleFunc("GET /tasks/{id}", h.getTask)
	mux.HandleFunc("GET /tasks/{id}/trace", h.trace)
	mux.HandleFunc("PUT /tasks/{id}/drafts/{draftId}", h.updateDraft)
	mux.HandleFunc("POST /tasks/{id}/attachments", h.addAttachment)
	mux.HandleFunc("POST /tasks/{id}/approvals/{approvalId}/decide", h.decideApproval)
	mux.HandleFunc("POST /tasks/{id}/handoffs", h.initiateHandoff)
	mux.HandleFunc("POST /handoffs/{id}/retry", h.retryHandoff)
	mux.HandleFunc("POST /handoffs/{id}/accept", h.acceptHandoff)
	mux.HandleFunc("POST /handoffs/{id}/reject", h.rejectHandoff)
	mux.HandleFunc("POST /handoffs/{id}/renew", h.renewLease)
	mux.HandleFunc("POST /tasks/{id}/side-effects", h.executeSideEffect)
	return mux
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, err error) {
	status := http.StatusBadRequest
	switch handoff.CodeOf(err) {
	case handoff.CodeNotFound:
		status = http.StatusNotFound
	case handoff.CodeStaleExecutor, handoff.CodeWrongReceiver:
		status = http.StatusForbidden
	case handoff.CodeLeaseExpired:
		status = http.StatusGone
	case handoff.CodeHandoffInFlight, handoff.CodeSideEffectInFlight, handoff.CodeHandoffNotActive:
		status = http.StatusConflict
	case handoff.CodeDeliveryFailed:
		status = http.StatusBadGateway
	}
	writeJSON(w, status, map[string]string{
		"code":    handoff.CodeOf(err),
		"message": err.Error(),
	})
}

func decode(r *http.Request, v any) error {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return errors.New("invalid JSON body: " + err.Error())
	}
	return nil
}
