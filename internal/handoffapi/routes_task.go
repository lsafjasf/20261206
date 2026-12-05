package handoffapi

import (
	"net/http"

	"handoffsvc/internal/handoff"
)

func (h *Handler) createTask(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID          string                   `json:"id"`
		Title       string                   `json:"title"`
		Owner       handoff.Executor         `json:"owner"`
		Drafts      []handoff.Draft          `json:"drafts"`
		Attachments []handoff.Attachment     `json:"attachments"`
		Approvals   []handoff.ApprovalAction `json:"approvals"`
		Goals       []handoff.Goal           `json:"goals"`
		MemoryRefs  []handoff.MemoryRef      `json:"memoryRefs"`
		Checkpoints []handoff.Checkpoint     `json:"checkpoints"`
	}
	if err := decode(r, &body); err != nil {
		writeError(w, &handoff.Error{Code: handoff.CodeInvalidInput, Message: err.Error()})
		return
	}
	task, err := h.svc.CreateTask(r.Context(), handoff.CreateTaskInput{
		ID:          body.ID,
		Title:       body.Title,
		Owner:       body.Owner,
		Drafts:      body.Drafts,
		Attachments: body.Attachments,
		Approvals:   body.Approvals,
		Goals:       body.Goals,
		MemoryRefs:  body.MemoryRefs,
		Checkpoints: body.Checkpoints,
	})
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, task)
}

func (h *Handler) getTask(w http.ResponseWriter, r *http.Request) {
	task, err := h.svc.GetTask(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, task)
}

func (h *Handler) trace(w http.ResponseWriter, r *http.Request) {
	var receiver *handoff.Executor
	if r.URL.Query().Has("receiverId") {
		receiver = &handoff.Executor{
			ID:      r.URL.Query().Get("receiverId"),
			Session: r.URL.Query().Get("receiverSession"),
		}
	}
	view, err := h.svc.Trace(r.Context(), r.PathValue("id"), receiver)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (h *Handler) updateDraft(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Actor   handoff.Executor `json:"actor"`
		Title   string           `json:"title"`
		Content string           `json:"content"`
	}
	if err := decode(r, &body); err != nil {
		writeError(w, &handoff.Error{Code: handoff.CodeInvalidInput, Message: err.Error()})
		return
	}
	task, err := h.svc.UpdateDraft(r.Context(), handoff.UpdateDraftInput{
		TaskID:  r.PathValue("id"),
		Actor:   body.Actor,
		DraftID: r.PathValue("draftId"),
		Title:   body.Title,
		Content: body.Content,
	})
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, task)
}

func (h *Handler) addAttachment(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Actor      handoff.Executor   `json:"actor"`
		Attachment handoff.Attachment `json:"attachment"`
	}
	if err := decode(r, &body); err != nil {
		writeError(w, &handoff.Error{Code: handoff.CodeInvalidInput, Message: err.Error()})
		return
	}
	task, err := h.svc.AddAttachment(r.Context(), r.PathValue("id"),
		body.Actor, body.Attachment)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, task)
}
