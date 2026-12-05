package guard

import (
	"errors"
	"fmt"
)

var (
	// ErrWritePaused is returned for every business write while at least one
	// capability change is unconfirmed.
	ErrWritePaused = errors.New("business writes paused until capability changes are confirmed")
	// ErrNotFound identifies a missing plan, step, change, or batch.
	ErrNotFound = errors.New("not found")
	// ErrConflict identifies a duplicate or terminal-state operation.
	ErrConflict = errors.New("conflict")
	// ErrInvalidRequest identifies malformed caller input.
	ErrInvalidRequest = errors.New("invalid request")
)

// UnavailableError explains why a plan cannot currently use a capability.
type UnavailableError struct {
	CapabilityID string
	Reason       string
}

func (e *UnavailableError) Error() string {
	return fmt.Sprintf("capability %q unavailable: %s", e.CapabilityID, e.Reason)
}
