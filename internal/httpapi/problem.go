package httpapi

import (
	"context"
	"encoding/json/v2"
	"errors"
	"log/slog"
	"net/http"

	"github.com/Morraban-Grid/gorest-grid/internal/domain"
)

// Codes that only exist at the HTTP layer.
const (
	codeUnauthorized         domain.Code = "unauthorized"
	codeForbidden            domain.Code = "forbidden"
	codeMethodNotAllowed     domain.Code = "method_not_allowed"
	codePayloadTooLarge      domain.Code = "payload_too_large"
	codeUnsupportedMediaType domain.Code = "unsupported_media_type"
	codeInternal             domain.Code = "internal_error"
)

var statusByCode = map[domain.Code]int{
	domain.CodeInvalidRequest: http.StatusBadRequest,
	domain.CodeNotFound:       http.StatusNotFound,
	domain.CodeUnavailable:    http.StatusServiceUnavailable,

	domain.CodeInsufficientCapacity: http.StatusConflict,
	domain.CodeClientLimitExceeded:  http.StatusConflict,
	domain.CodeSlotClosed:           http.StatusConflict,
	domain.CodeSlotStarted:          http.StatusConflict,
	domain.CodeHoldReleased:         http.StatusConflict,
	domain.CodeHoldConfirmed:        http.StatusConflict,
	domain.CodeCapacityConflict:     http.StatusConflict,
	domain.CodeHoldExpired:          http.StatusGone,
	domain.CodeKeyReused:            http.StatusUnprocessableEntity,

	codeUnauthorized:         http.StatusUnauthorized,
	codeForbidden:            http.StatusForbidden,
	codeMethodNotAllowed:     http.StatusMethodNotAllowed,
	codePayloadTooLarge:      http.StatusRequestEntityTooLarge,
	codeUnsupportedMediaType: http.StatusUnsupportedMediaType,
	codeInternal:             http.StatusInternalServerError,
}

// problem is an RFC 9457 body (FR-16).
type problem struct {
	Type      string      `json:"type"`
	Title     string      `json:"title"`
	Status    int         `json:"status"`
	Code      domain.Code `json:"code"`
	Detail    string      `json:"detail,omitempty"`
	RequestID string      `json:"request_id,omitempty"`
}

type requestIDKey struct{}

func requestID(ctx context.Context) string {
	id, _ := ctx.Value(requestIDKey{}).(string)
	return id
}

func writeProblem(w http.ResponseWriter, r *http.Request, code domain.Code, detail string) {
	status, ok := statusByCode[code]
	if !ok {
		status, code, detail = http.StatusInternalServerError, codeInternal, ""
	}
	switch status {
	case http.StatusUnauthorized:
		w.Header().Set("WWW-Authenticate", "Bearer")
	case http.StatusServiceUnavailable:
		w.Header().Set("Retry-After", "1")
	}
	writeBody(w, status, "application/problem+json", problem{
		Type:      "about:blank",
		Title:     http.StatusText(status),
		Status:    status,
		Code:      code,
		Detail:    detail,
		RequestID: requestID(r.Context()),
	})
}

// writeError reports a use case failure. Unexpected errors are logged and
// hidden from the caller.
func writeError(logger *slog.Logger, w http.ResponseWriter, r *http.Request, err error) {
	var known *domain.Error
	if !errors.As(err, &known) {
		logger.ErrorContext(r.Context(), "request failed", "request_id", requestID(r.Context()), "error", err)
		writeProblem(w, r, codeInternal, "")
		return
	}
	if known.Code == domain.CodeUnavailable {
		logger.WarnContext(r.Context(), "unavailable", "request_id", requestID(r.Context()), "error", err)
	}
	writeProblem(w, r, known.Code, known.Detail)
}

func writeBody(w http.ResponseWriter, status int, contentType string, body any) {
	w.Header().Set("Content-Type", contentType)
	w.WriteHeader(status)
	// A write error means the client went away; there is nothing left to do.
	_ = json.MarshalWrite(w, body)
}
