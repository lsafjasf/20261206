package handoffapi

import (
	"net/http"

	"handoffsvc/internal/handoff"
)

func (h *Handler) decideApproval(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Actor  handoff.Executor `json:"actor"`
		Status string           `json:"status"`
	}
	if err := decode(r, &body); err != nil {
		writeError(w, &handoff.Error{Code: handoff.CodeInvalidInput, Message: err.Error()})
		return
	}
	task, err := h.svc.DecideApproval(r.Context(), r.PathValue("id"),
		body.Actor, r.PathValue("approvalId"), body.Status)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, task)
}

func (h *Handler) initiateHandoff(w http.ResponseWriter, r *http.Request) {
	var body struct {
		From   handoff.Executor `json:"from"`
		To     handoff.Executor `json:"to"`
		Reason string           `json:"reason"`
	}
	if err := decode(r, &body); err != nil {
		writeError(w, &handoff.Error{Code: handoff.CodeInvalidInput, Message: err.Error()})
		return
	}
	pkg, err := h.svc.InitiateHandoff(r.Context(), handoff.InitiateHandoffInput{
		TaskID: r.PathValue("id"),
		From:   body.From,
		To:     body.To,
		Reason: body.Reason,
	})
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, pkg)
}

func (h *Handler) retryHandoff(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Actor handoff.Executor `json:"actor"`
	}
	if err := decode(r, &body); err != nil {
		writeError(w, &handoff.Error{Code: handoff.CodeInvalidInput, Message: err.Error()})
		return
	}
	pkg, err := h.svc.RetryHandoff(r.Context(), r.PathValue("id"), body.Actor)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, pkg)
}

func (h *Handler) acceptHandoff(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Receiver handoff.Executor `json:"receiver"`
	}
	if err := decode(r, &body); err != nil {
		writeError(w, &handoff.Error{Code: handoff.CodeInvalidInput, Message: err.Error()})
		return
	}
	pkg, err := h.svc.AcceptHandoff(r.Context(), r.PathValue("id"), body.Receiver)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, pkg)
}

func (h *Handler) rejectHandoff(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Receiver handoff.Executor `json:"receiver"`
		Reason   string           `json:"reason"`
	}
	if err := decode(r, &body); err != nil {
		writeError(w, &handoff.Error{Code: handoff.CodeInvalidInput, Message: err.Error()})
		return
	}
	pkg, err := h.svc.RejectHandoff(r.Context(), r.PathValue("id"),
		body.Receiver, body.Reason)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, pkg)
}

func (h *Handler) renewLease(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Receiver handoff.Executor `json:"receiver"`
	}
	if err := decode(r, &body); err != nil {
		writeError(w, &handoff.Error{Code: handoff.CodeInvalidInput, Message: err.Error()})
		return
	}
	lease, err := h.svc.RenewLease(r.Context(), r.PathValue("id"), body.Receiver)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, lease)
}

func (h *Handler) executeSideEffect(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Actor handoff.Executor `json:"actor"`
		Kind  string           `json:"kind"`
		Key   string           `json:"key"`
	}
	if err := decode(r, &body); err != nil {
		writeError(w, &handoff.Error{Code: handoff.CodeInvalidInput, Message: err.Error()})
		return
	}
	result, err := h.svc.ExecuteSideEffect(r.Context(), r.PathValue("id"),
		body.Kind, body.Key, body.Actor)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}
