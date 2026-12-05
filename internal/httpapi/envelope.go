// Package httpapi exposes the pipeline over HTTP with versioned response
// envelopes that carry the serving-model version on every reply.
package httpapi

import (
	"encoding/json"
	"net/http"

	"datasentinel/internal/auth"
	"datasentinel/internal/model"
)

const apiVersion = "v1"

// Envelope is the uniform, versioned service response. LeakPath is populated
// only when the caller's role permits leak visibility.
type Envelope struct {
	APIVersion string        `json:"api_version"`
	Model      model.Version `json:"model"`
	Role       auth.Role     `json:"role"`
	Data       any           `json:"data,omitempty"`
	Error      *APIError     `json:"error,omitempty"`
}

// APIError is a stable, machine-readable error body.
type APIError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type responder struct {
	registry *model.Registry
}

func (r *responder) write(w http.ResponseWriter, status int, role auth.Role, data any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(Envelope{
		APIVersion: apiVersion,
		Model:      r.registry.Active(),
		Role:       role,
		Data:       data,
	})
}

func (r *responder) fail(w http.ResponseWriter, status int, role auth.Role, code, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(Envelope{
		APIVersion: apiVersion,
		Model:      r.registry.Active(),
		Role:       role,
		Error:      &APIError{Code: code, Message: msg},
	})
}
