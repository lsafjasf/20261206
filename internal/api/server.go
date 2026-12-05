package api

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	"toolplan/internal/domain"
	"toolplan/internal/mock"
	"toolplan/internal/store"
)

type Server struct {
	store *store.Store
	mock  *mock.Mock
	mux   *http.ServeMux
	now   func() time.Time
}

type errorBody struct {
	Error apiError `json:"error"`
}

type apiError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func New(st *store.Store, local *mock.Mock) *Server {
	s := &Server{
		store: st,
		mock:  local,
		mux:   http.NewServeMux(),
		now:   func() time.Time { return time.Now().UTC() },
	}
	s.routes()
	return s
}

func (s *Server) Handler() http.Handler {
	return s.mux
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /healthz", s.health)
	s.mux.HandleFunc("GET /api/v1/mock/tools", s.mockTools)
	s.mux.HandleFunc("GET /api/v1/mock/users", s.mockUsers)
	s.mux.HandleFunc("POST /api/v1/mock/tools/{id}/mode", s.mockSetMode)
	s.mux.HandleFunc("POST /api/v1/mock/tools/{id}/version", s.mockSetVersion)
	s.mux.HandleFunc("POST /api/v1/mock/tools/{id}/degrade", s.mockDegrade)
	s.mux.HandleFunc("POST /api/v1/mock/tools/{id}/restore", s.mockRestore)
	s.mux.HandleFunc("PUT /api/v1/mock/users/{id}/permissions", s.mockSetPermissions)
	s.mux.HandleFunc("POST /api/v1/mock/reset", s.mockReset)
	s.mux.HandleFunc("POST /api/v1/plans", s.createPlan)
	s.mux.HandleFunc("GET /api/v1/plans/{id}", s.getPlan)
	s.mux.HandleFunc("GET /api/v1/plans/{id}/replay", s.replayPlan)
	s.mux.HandleFunc("POST /api/v1/plans/{id}/approve", s.approvePlan)
	s.mux.HandleFunc("POST /api/v1/plans/{id}/execute", s.executePlan)
	s.mux.HandleFunc("GET /api/v1/audit", s.audit)
	s.mux.HandleFunc("GET /api/v1/failures", s.failures)
}

func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":         "ok",
		"api_version":    "v1",
		"data_directory": s.store.Root(),
		"time":           s.now(),
	})
}

func (s *Server) audit(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"path":    s.store.AuditPath(),
		"records": s.store.Audit(),
	})
}

func (s *Server) failures(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"path":    s.store.FailuresPath(),
		"records": s.store.Failures(),
	})
}

func (s *Server) actor(request *http.Request, bodyActor string) string {
	if id := strings.TrimSpace(request.Header.Get("X-User-ID")); id != "" {
		return id
	}
	if id := strings.TrimSpace(bodyActor); id != "" {
		return id
	}
	return "alice"
}

func decodeJSON(w http.ResponseWriter, request *http.Request, target any) error {
	request.Body = http.MaxBytesReader(w, request.Body, 1<<20)
	decoder := json.NewDecoder(request.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("invalid JSON body: %w", err)
	}
	var extra any
	if err := decoder.Decode(&extra); err != nil {
		if errors.Is(err, io.EOF) {
			return nil
		}
		return errors.New("request body must contain one JSON object")
	}
	return errors.New("request body must contain one JSON object")
}

func decodeOptionalJSON(w http.ResponseWriter, request *http.Request, target any) error {
	if request.ContentLength == 0 {
		return nil
	}
	request.Body = http.MaxBytesReader(w, request.Body, 1<<20)
	decoder := json.NewDecoder(request.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		if errors.Is(err, io.EOF) {
			return nil
		}
		return fmt.Errorf("invalid JSON body: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(false)
	_ = encoder.Encode(payload)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, errorBody{Error: apiError{Code: code, Message: message}})
}

func newID(prefix string) string {
	const alphabet = "abcdefghijklmnopqrstuvwxyz0123456789"
	raw := make([]byte, 10)
	if _, err := rand.Read(raw); err != nil {
		return fmt.Sprintf("%s-%d", prefix, time.Now().UnixNano())
	}
	for i := range raw {
		raw[i] = alphabet[int(raw[i])%len(alphabet)]
	}
	return prefix + "-" + hex.EncodeToString(raw)
}

func permissionChecks(required, granted []string, at time.Time) []domain.PermissionCheck {
	have := make(map[string]bool, len(granted))
	for _, permission := range granted {
		have[permission] = true
	}
	checks := make([]domain.PermissionCheck, 0, len(required))
	for _, permission := range uniqueSorted(required) {
		checks = append(checks, domain.PermissionCheck{
			Permission: permission,
			Granted:    have[permission],
			CheckedAt:  at.UTC(),
		})
	}
	return checks
}

func missingPermissions(checks []domain.PermissionCheck) []string {
	var missing []string
	for _, check := range checks {
		if !check.Granted {
			missing = append(missing, check.Permission)
		}
	}
	return missing
}

func uniqueSorted(values []string) []string {
	seen := make(map[string]bool, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	sort.Strings(out)
	return out
}
