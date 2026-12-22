// Package domain holds the business types and rules. It does no I/O.
package domain

// Code identifies a business error. The values are part of the API contract.
type Code string

// Error codes.
const (
	CodeInvalidRequest Code = "invalid_request"
	CodeNotFound       Code = "not_found"
	CodeUnavailable    Code = "unavailable"

	CodeInsufficientCapacity Code = "insufficient_capacity"
	CodeClientLimitExceeded  Code = "client_limit_exceeded"
	CodeSlotClosed           Code = "slot_closed"
	CodeSlotStarted          Code = "slot_started"
	CodeHoldReleased         Code = "hold_released"
	CodeHoldConfirmed        Code = "hold_confirmed"
	CodeHoldExpired          Code = "hold_expired"
	CodeCapacityConflict     Code = "capacity_conflict"
	CodeKeyReused            Code = "idempotency_key_reused"
)

// Error is a failure the caller can act on.
type Error struct {
	Code   Code
	Detail string
}

func (e *Error) Error() string { return string(e.Code) + ": " + e.Detail }

// Is matches any *Error with the same code.
func (e *Error) Is(target error) bool {
	other, ok := target.(*Error)
	return ok && other.Code == e.Code
}

// Invalid builds an invalid_request error.
func Invalid(detail string) error { return &Error{Code: CodeInvalidRequest, Detail: detail} }

// NotFound builds a not_found error.
func NotFound(detail string) error { return &Error{Code: CodeNotFound, Detail: detail} }
