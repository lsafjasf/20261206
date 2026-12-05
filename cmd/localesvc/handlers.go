package main

import (
	"encoding/json"
	"net/http"

	"localesvc/internal/service"
)

type checkRequest struct {
	Fields []service.Field `json:"fields"`
}

func handleCheck(svc *service.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req checkRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		results := make([]service.FieldResult, 0, len(req.Fields))
		for _, field := range req.Fields {
			res, err := svc.Check(field)
			if err != nil {
				writeError(w, http.StatusBadRequest, err)
				return
			}
			results = append(results, res)
		}
		if err := svc.Save(); err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"results": results})
	}
}

type reviseRequest struct {
	Localized string `json:"localized"`
	Reason    string `json:"reason"`
}

func handleRevise(svc *service.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		var req reviseRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		if req.Localized == "" {
			writeError(w, http.StatusBadRequest, errEmpty("localized"))
			return
		}
		res, err := svc.Revise(id, req.Localized, req.Reason)
		if err != nil {
			writeError(w, http.StatusNotFound, err)
			return
		}
		if err := svc.Save(); err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
		writeJSON(w, http.StatusOK, res)
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}

type msgError string

func (e msgError) Error() string { return string(e) }

func errEmpty(field string) error { return msgError(field + " must not be empty") }
