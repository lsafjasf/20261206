// Package model defines the domain types shared by storage, the
// reconciliation service and the HTTP layer.
package model

import (
	"errors"
	"time"
)

// Status is the externally visible processing state of an idempotency key.
type Status string

const (
	// StatusNotExecuted means no side effect is currently in effect (never
	// ran, or the effect was undone by a successful compensation).
	StatusNotExecuted Status = "not_executed"
	// StatusExecuting means a lease is held and a side effect may be in flight.
	StatusExecuting Status = "executing"
	// StatusSuccess means the side effect is confirmed to have taken effect.
	StatusSuccess Status = "success"
	// StatusUnknown means the true outcome cannot be determined; the key is
	// frozen and must reject every subsequent write.
	StatusUnknown Status = "frozen_unknown"
)

// DisplayStatus groups internal processing states into the four buckets shown
// on the status page.
func DisplayStatus(s Status) Status {
	switch s {
	case StatusNotExecuted, StatusExecuting, StatusSuccess, StatusUnknown:
		return s
	default:
		return StatusUnknown
	}
}

var (
	// ErrNotFound is returned when an idempotency key has no record yet.
	ErrNotFound = errors.New("idempotency record not found")
	// ErrFrozen is returned when a key is in the unknown state and rejects
	// every mutating operation.
	ErrFrozen = errors.New("record is frozen due to unknown downstream state")
	// ErrLeaseInvalid is returned when the caller presents no lease, a lease
	// for another key, or a superseded fencing token.
	ErrLeaseInvalid = errors.New("lease missing or superseded")
	// ErrParamMismatch is returned when a repeated request reuses an
	// idempotency key with different action/parameters.
	ErrParamMismatch = errors.New("idempotency key reused with different parameters")
	// ErrInvalidArgument is returned for malformed requests.
	ErrInvalidArgument = errors.New("invalid argument")
)

// Source records who created or last touched a record, so an old agent
// recovering after a timeout can be identified rather than silently trusted.
type Source struct {
	AgentID   string    `json:"agentId"`
	RequestID string    `json:"requestId,omitempty"`
	Address   string    `json:"address,omitempty"`
	At        time.Time `json:"at"`
}

// Lease is the time-bounded ownership claim on an idempotency key. Every
// re-acquisition or renewal increments FencingToken, which is used to fence
// off stale agents that come back from a timeout.
type Lease struct {
	ID           string    `json:"id"`
	Key          string    `json:"key"`
	Holder       Source    `json:"holder"`
	AcquiredAt   time.Time `json:"acquiredAt"`
	ExpiresAt    time.Time `json:"expiresAt"`
	FencingToken int64     `json:"fencingToken"`
	RenewedAt    time.Time `json:"renewedAt,omitempty"`
}

// ValidAt reports whether the lease is still held at instant now.
func (l Lease) ValidAt(now time.Time) bool {
	return !l.ExpiresAt.Before(now) && !l.ExpiresAt.Equal(now)
}

// FailureRecord is an append-only entry describing a failed attempt, kept on
// the record even after later attempts succeed.
type FailureRecord struct {
	Attempt       int       `json:"attempt"`
	Stage         string    `json:"stage"`
	Reason        string    `json:"reason"`
	DownstreamRef string    `json:"downstreamRef,omitempty"`
	ObservedAt    time.Time `json:"observedAt"`
	Source        Source    `json:"source"`
}

// CompResult describes the outcome of a compensation action.
type CompResult struct {
	Compensated   bool      `json:"compensated"`
	Action        string    `json:"action"`
	DownstreamRef string    `json:"downstreamRef,omitempty"`
	Detail        string    `json:"detail,omitempty"`
	At            time.Time `json:"at"`
	By            Source    `json:"by"`
}

// Record is the full reconciliation state persisted for one idempotency key.
type Record struct {
	Key           string          `json:"key"`
	Status        Status          `json:"status"`
	Action        string          `json:"action"`
	ParamHash     string          `json:"paramHash"`
	Params        map[string]any  `json:"params,omitempty"`
	Source        Source          `json:"source"`
	Lease         *Lease          `json:"lease,omitempty"`
	Attempts      int             `json:"attempts"`
	Failures      []FailureRecord `json:"failures,omitempty"`
	DownstreamRef string          `json:"downstreamRef,omitempty"`
	Compensation  *CompResult     `json:"compensation,omitempty"`
	CreatedAt     time.Time       `json:"createdAt"`
	UpdatedAt     time.Time       `json:"updatedAt"`
}

// State is the on-disk JSON document.
type State struct {
	Version int                `json:"version"`
	Records map[string]*Record `json:"records"`
	SavedAt time.Time          `json:"savedAt"`
}
