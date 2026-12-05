package httpapi

import (
	"encoding/json"
	"net/http"

	"regressionselector/internal/app"
	"regressionselector/internal/domain"
)

// Server 用 Go 标准库 net/http 暴露回归子集服务。
type Server struct {
	app *app.App
	mux *http.ServeMux
}

// New 构造 HTTP 服务并注册路由。
func New(application *app.App) *Server {
	server := &Server{app: application, mux: http.NewServeMux()}
	server.routes()
	return server
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /healthz", s.health)
	s.mux.HandleFunc("GET /samples", s.listSamples)
	s.mux.HandleFunc("POST /select", s.handleSelect)
	s.mux.HandleFunc("POST /runs", s.run)
}

// Handler 返回可挂载的根处理器。
func (s *Server) Handler() http.Handler { return s.mux }

func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) listSamples(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"samples": s.app.Samples})
}

type selectRequest struct {
	Change domain.ChangeRequest `json:"change"`
}

func (s *Server) handleSelect(w http.ResponseWriter, r *http.Request) {
	var request selectRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		writeError(w, http.StatusBadRequest, "请求体不是合法 JSON: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.app.Select(request.Change))
}

type runRequest struct {
	Token          string               `json:"token"`
	Change         domain.ChangeRequest `json:"change"`
	DriftSampleIDs []string             `json:"driftSampleIds"`
	OutDir         string               `json:"outDir"`
}

func (s *Server) run(w http.ResponseWriter, r *http.Request) {
	var request runRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		writeError(w, http.StatusBadRequest, "请求体不是合法 JSON: "+err.Error())
		return
	}
	if request.OutDir == "" {
		request.OutDir = "out/run"
	}
	result := s.app.Run(request.Token, request.Change, request.DriftSampleIDs, request.OutDir)
	status := http.StatusOK
	if result.Err != nil {
		status = http.StatusUnprocessableEntity
	}
	writeJSON(w, status, map[string]any{
		"report": result.Report,
		"paths":  result.Paths,
		"error":  errorString(result.Err),
	})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func errorString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
