package handoff

import "errors"

// Error codes are stable strings so transport layers (HTTP) can map them.
const (
	CodeNotFound           = "not_found"
	CodeStaleExecutor      = "stale_executor"
	CodeLeaseExpired       = "lease_expired"
	CodeWrongReceiver      = "wrong_receiver"
	CodeHandoffNotActive   = "handoff_not_active"
	CodeHandoffInFlight    = "handoff_in_flight"
	CodeSideEffectInFlight = "side_effect_in_flight"
	CodeInvalidInput       = "invalid_input"
	CodeDeliveryFailed     = "delivery_failed"
)

// Error is a typed domain error carrying a machine-readable code.
type Error struct {
	Code    string
	Message string
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

func newError(code, msg string) *Error {
	return &Error{Code: code, Message: msg}
}

// CodeOf extracts a domain error code, defaulting to invalid_input.
func CodeOf(err error) string {
	var de *Error
	if errors.As(err, &de) {
		return de.Code
	}
	return CodeInvalidInput
}

// Is lets errors.Is match typed errors by code.
func (e *Error) Is(target error) bool {
	var de *Error
	if errors.As(target, &de) {
		return de.Code == e.Code
	}
	return false
}
