package api

import (
	"fmt"
	"net/http"
	"strings"

	"toolplan/internal/domain"
)

type modeRequest struct {
	Mode domain.ToolMode `json:"mode"`
}

type permissionsRequest struct {
	Permissions []string `json:"permissions"`
}

type versionRequest struct {
	Version string `json:"version"`
}

func (s *Server) mockTools(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"tools": s.mock.Tools()})
}

func (s *Server) mockUsers(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"users": s.mock.Users()})
}

func (s *Server) mockSetMode(w http.ResponseWriter, request *http.Request) {
	var body modeRequest
	if err := decodeJSON(w, request, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if body.Mode != domain.ModeNormal && body.Mode != domain.ModeDegraded && body.Mode != domain.ModeUnavailable {
		writeError(w, http.StatusBadRequest, "invalid_mode", "mode must be normal, degraded or unavailable")
		return
	}
	s.setToolMode(w, request.PathValue("id"), body.Mode)
}

func (s *Server) mockSetVersion(w http.ResponseWriter, request *http.Request) {
	var body versionRequest
	if err := decodeJSON(w, request, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if strings.TrimSpace(body.Version) == "" {
		writeError(w, http.StatusBadRequest, "invalid_version", "version is required")
		return
	}
	tool, err := s.mock.SetVersion(request.PathValue("id"), body.Version)
	if err != nil {
		writeError(w, http.StatusNotFound, "tool_not_found", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tool": tool})
}

func (s *Server) mockDegrade(w http.ResponseWriter, request *http.Request) {
	s.setToolMode(w, request.PathValue("id"), domain.ModeDegraded)
}

func (s *Server) mockRestore(w http.ResponseWriter, request *http.Request) {
	s.setToolMode(w, request.PathValue("id"), domain.ModeNormal)
}

func (s *Server) setToolMode(w http.ResponseWriter, toolID string, mode domain.ToolMode) {
	tool, err := s.mock.SetMode(toolID, mode)
	if err != nil {
		writeError(w, http.StatusNotFound, "tool_not_found", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tool": tool})
}

func (s *Server) mockSetPermissions(w http.ResponseWriter, request *http.Request) {
	var body permissionsRequest
	if err := decodeJSON(w, request, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	user, err := s.mock.SetPermissions(request.PathValue("id"), body.Permissions)
	if err != nil {
		writeError(w, http.StatusNotFound, "user_not_found", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"user": user})
}

func (s *Server) mockReset(w http.ResponseWriter, _ *http.Request) {
	if err := s.mock.Reset(); err != nil {
		writeError(w, http.StatusInternalServerError, "mock_reset_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status": fmt.Sprintf("reset from %s", "fixture"),
		"tools":  s.mock.Tools(),
		"users":  s.mock.Users(),
	})
}
