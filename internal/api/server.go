package api

import (
	"encoding/json"
	"errors"
	"net/http"

	"attackcorpus/internal/corpus"
)

// Server 持有语料服务并暴露 REST 接口。
type Server struct {
	svc *corpus.Service
}

// NewServer 组装路由，全部接口只依赖标准库 net/http。
func NewServer(svc *corpus.Service) http.Handler {
	s := &Server{svc: svc}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.health)
	mux.HandleFunc("POST /api/v1/samples", s.addSample)
	mux.HandleFunc("GET /api/v1/samples", s.listSamples)
	mux.HandleFunc("GET /api/v1/records", s.listRecords)
	mux.HandleFunc("GET /api/v1/samples/{id}", s.getSample)
	mux.HandleFunc("POST /api/v1/samples/{id}/run", s.runSample)
	mux.HandleFunc("GET /api/v1/samples/{id}/evidence", s.evidence)
	mux.HandleFunc("POST /api/v1/samples/{id}/withdraw", s.withdraw)
	mux.HandleFunc("POST /api/v1/samples/{id}/reactivate", s.reactivate)
	mux.HandleFunc("GET /api/v1/gate", s.getGate)
	mux.HandleFunc("POST /api/v1/gate/evaluate", s.evaluateGate)
	return mux
}

func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

type errorBody struct {
	Error string `json:"error"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, corpus.ErrNotFound):
		writeJSON(w, http.StatusNotFound, errorBody{Error: err.Error()})
	case errors.Is(err, corpus.ErrDuplicate):
		writeJSON(w, http.StatusConflict, errorBody{Error: err.Error()})
	default:
		writeJSON(w, http.StatusBadRequest, errorBody{Error: err.Error()})
	}
}

func decode(r *http.Request, v any) error {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return errors.New("invalid JSON body: " + err.Error())
	}
	return nil
}
