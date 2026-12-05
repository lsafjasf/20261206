package httpapi

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"runtimeguard/internal/domain"
	"runtimeguard/internal/mock"
)

func (s *Server) mockCapabilities(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"capabilities": s.mock.List(), "write_gate": s.engine.Gate(),
	})
}

type mockAddRequest struct {
	Caller     string            `json:"caller"`
	Capability domain.Capability `json:"capability"`
}

func (s *Server) mockAdd(w http.ResponseWriter, r *http.Request) {
	var req mockAddRequest
	if err := decodeJSON(r, &req); err != nil {
		s.writeError(w, wrapInvalid(err))
		return
	}
	cap, err := s.mock.Add(req.Caller, req.Capability)
	if err != nil {
		writeMockError(w, err)
		return
	}
	report, scanErr := s.engine.Scan()
	writeJSON(w, http.StatusCreated, map[string]any{
		"capability": cap, "scan": report, "scan_error": errorText(scanErr),
	})
}

func (s *Server) mockUpdate(w http.ResponseWriter, r *http.Request) {
	var req mockAddRequest
	if err := decodeJSON(r, &req); err != nil {
		s.writeError(w, wrapInvalid(err))
		return
	}
	cap, err := s.mock.Update(req.Caller, req.Capability)
	if err != nil {
		writeMockError(w, err)
		return
	}
	report, scanErr := s.engine.Scan()
	writeJSON(w, http.StatusOK, map[string]any{
		"capability": cap, "scan": report, "scan_error": errorText(scanErr),
	})
}

type mockRemoveRequest struct {
	Caller string `json:"caller"`
	ID     string `json:"id"`
}

func (s *Server) mockRemove(w http.ResponseWriter, r *http.Request) {
	var req mockRemoveRequest
	if err := decodeJSON(r, &req); err != nil {
		s.writeError(w, wrapInvalid(err))
		return
	}
	cap, err := s.mock.Remove(req.Caller, req.ID)
	if err != nil {
		writeMockError(w, err)
		return
	}
	report, scanErr := s.engine.Scan()
	writeJSON(w, http.StatusOK, map[string]any{
		"removed": cap, "scan": report, "scan_error": errorText(scanErr),
	})
}

type mockDelayRequest struct {
	Caller string    `json:"caller"`
	ID     string    `json:"id"`
	Until  time.Time `json:"until"`
}

func (s *Server) mockDelay(w http.ResponseWriter, r *http.Request) {
	var req mockDelayRequest
	if err := decodeJSON(r, &req); err != nil {
		s.writeError(w, wrapInvalid(err))
		return
	}
	cap, err := s.mock.Delay(req.Caller, req.ID, req.Until)
	if err != nil {
		writeMockError(w, err)
		return
	}
	report, scanErr := s.engine.Scan()
	writeJSON(w, http.StatusOK, map[string]any{
		"capability": cap, "scan": report, "scan_error": errorText(scanErr),
	})
}

type mockInvokeRequest struct {
	Caller       string `json:"caller"`
	CapabilityID string `json:"capability_id"`
	Operation    string `json:"operation"`
}

func (s *Server) mockInvoke(w http.ResponseWriter, r *http.Request) {
	var req mockInvokeRequest
	if err := decodeJSON(r, &req); err != nil {
		s.writeError(w, wrapInvalid(err))
		return
	}
	rec, err := s.mock.Invoke(req.Caller, req.CapabilityID, req.Operation)
	if err != nil {
		if errors.Is(err, mock.ErrCapabilityDelayed) {
			writeJSON(w, http.StatusAccepted, map[string]any{
				"call": rec, "pending": true,
			})
		} else {
			writeMockError(w, err)
		}
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"call": rec})
}

func (s *Server) mockCalls(w http.ResponseWriter, r *http.Request) {
	caller := strings.TrimSpace(r.URL.Query().Get("caller"))
	status := mock.CallStatus(strings.TrimSpace(r.URL.Query().Get("status")))
	records := s.mock.Calls(caller, status)
	writeJSON(w, http.StatusOK, map[string]any{
		"calls": records, "caller": caller, "status": status,
	})
}

func writeMockError(w http.ResponseWriter, err error) {
	status, code := http.StatusBadRequest, "mock_operation_failed"
	switch {
	case errors.Is(err, mock.ErrCapabilityNotFound):
		status, code = http.StatusNotFound, "capability_not_found"
	case errors.Is(err, mock.ErrCapabilityExists):
		status, code = http.StatusConflict, "capability_exists"
	case errors.Is(err, mock.ErrCallerRequired):
		status, code = http.StatusBadRequest, "caller_required"
	case errors.Is(err, mock.ErrCapabilityDelayed):
		status, code = http.StatusConflict, "capability_delayed"
	}
	writeJSON(w, status, errorResponse{Error: errorBody{Code: code, Message: err.Error()}})
}

func errorText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
