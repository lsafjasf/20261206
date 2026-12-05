// Package server wires the store, relocation engine and permission
// directory to a net/http handler using only the Go standard library.
package server

import (
	"encoding/json"
	"net/http"

	"github.com/lsafjasf/20261206/internal/auth"
	"github.com/lsafjasf/20261206/internal/relocate"
	"github.com/lsafjasf/20261206/internal/store"
)

// Server holds the service dependencies.
type Server struct {
	store  *store.Store
	engine *relocate.Engine
	dir    *auth.Directory
	mux    *http.ServeMux
}

// New constructs the HTTP server with all routes registered.
func New(st *store.Store, engine *relocate.Engine, dir *auth.Directory) *Server {
	s := &Server{store: st, engine: engine, dir: dir, mux: http.NewServeMux()}
	s.routes()
	return s
}

// ServeHTTP implements http.Handler.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /api/health", s.handleHealth)
	s.mux.HandleFunc("GET /api/documents/current", s.handleDocument)
	s.mux.HandleFunc("GET /api/versions", s.handleListVersions)
	s.mux.HandleFunc("GET /api/versions/{id}", s.handleGetVersion)
	s.mux.HandleFunc("GET /api/annotations", s.handleListAnnotations)
	s.mux.HandleFunc("GET /api/annotations/{id}", s.handleGetAnnotation)
	s.mux.HandleFunc("GET /api/compare/{versionID}", s.handleCompare)
	s.mux.HandleFunc("POST /api/relocations", s.handleRelocate)
	s.mux.HandleFunc("GET /api/batches", s.handleListBatches)
	s.mux.HandleFunc("GET /api/batches/{id}", s.handleGetBatch)
	s.mux.HandleFunc("POST /api/confirmations", s.handleConfirm)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}

type errorBody struct {
	Error string `json:"error"`
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, errorBody{Error: msg})
}

// requireUser extracts and validates the X-User-ID header.
func (s *Server) requireUser(w http.ResponseWriter, r *http.Request) (string, bool) {
	user := r.Header.Get("X-User-ID")
	if user == "" {
		writeError(w, http.StatusUnauthorized, "缺少 X-User-ID 请求头")
		return "", false
	}
	if _, ok := s.dir.RoleOf(user); !ok {
		writeError(w, http.StatusForbidden, "未知用户，无访问权限")
		return "", false
	}
	return user, true
}

// authorize enforces an action against a specific version's kind.
func (s *Server) authorize(w http.ResponseWriter, user string, action auth.Action, versionID string) bool {
	v, ok := s.store.GetVersion(versionID)
	if !ok {
		writeError(w, http.StatusNotFound, "版本不存在: "+versionID)
		return false
	}
	if err := s.dir.Authorize(user, action, v.Kind); err != nil {
		writeError(w, http.StatusForbidden, err.Error())
		return false
	}
	return true
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		writeError(w, http.StatusBadRequest, "请求体 JSON 无效: "+err.Error())
		return false
	}
	return true
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}
