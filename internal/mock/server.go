// Package mock provides a local replay server for candidate scores
// and dispute items. Every call is authenticated, authorized against
// a permission table, and recorded as a receipt.
package mock

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Permission names.
const (
	PermReplayScores   = "replay:scores"
	PermReplayDisputes = "replay:disputes"
	PermReadReceipts   = "receipts:read"
)

// Caller is an authenticated identity with granted permissions.
type Caller struct {
	Name        string   `json:"name"`
	Token       string   `json:"token"`
	Permissions []string `json:"permissions"`
}

// AuthConfig maps callers to permissions; loaded from JSON.
type AuthConfig struct {
	Callers []Caller `json:"callers"`
}

// Receipt records one accepted (or rejected) replay call.
type Receipt struct {
	ID          string    `json:"id"`
	At          time.Time `json:"at"`
	Caller      string    `json:"caller"`
	Action      string    `json:"action"`
	ItemCount   int       `json:"item_count"`
	PayloadHash string    `json:"payload_hash"`
	Accepted    bool      `json:"accepted"`
	Detail      string    `json:"detail,omitempty"`
}

// CandidateScore is a replayed candidate score item.
type CandidateScore struct {
	Model    string  `json:"model"`
	SampleID string  `json:"sample_id"`
	Score    float64 `json:"score"`
}

// DisputeItem is a replayed dispute over an existing score.
type DisputeItem struct {
	Model    string `json:"model"`
	SampleID string `json:"sample_id"`
	Reason   string `json:"reason"`
}

// Server is the local mock replay server.
type Server struct {
	mu           sync.Mutex
	auth         AuthConfig
	receiptsPath string
	Scores       []CandidateScore `json:"scores"`
	Disputes     []DisputeItem    `json:"disputes"`
}

// NewServer loads the auth config and prepares the receipts log.
func NewServer(authPath, receiptsPath string) (*Server, error) {
	data, err := os.ReadFile(authPath)
	if err != nil {
		return nil, fmt.Errorf("read auth config: %w", err)
	}
	var cfg AuthConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parse auth config: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(receiptsPath), 0o755); err != nil {
		return nil, err
	}
	return &Server{auth: cfg, receiptsPath: receiptsPath}, nil
}

// Handler returns the HTTP handler with all replay routes.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /replay/scores", s.handleReplayScores)
	mux.HandleFunc("POST /replay/disputes", s.handleReplayDisputes)
	mux.HandleFunc("GET /receipts", s.handleReceipts)
	return mux
}
