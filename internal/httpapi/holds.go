package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"time"
	"uuid"

	"github.com/Morraban-Grid/gorest-grid/internal/auth"
	"github.com/Morraban-Grid/gorest-grid/internal/domain"
)

const (
	idempotencyHeader = "Idempotency-Key"
	replayedHeader    = "Idempotent-Replayed"
)

// HoldService is what the hold and reservation endpoints need.
type HoldService interface {
	Create(ctx context.Context, clientID string, slotID uuid.UUID, key string, input domain.NewHold) (domain.Hold, bool, error)
	Get(ctx context.Context, clientID string, id uuid.UUID) (domain.Hold, error)
	Confirm(ctx context.Context, clientID string, id uuid.UUID) (domain.Reservation, error)
	Release(ctx context.Context, clientID string, id uuid.UUID) error
	Reservation(ctx context.Context, clientID string, id uuid.UUID) (domain.Reservation, error)
	Cancel(ctx context.Context, clientID string, id uuid.UUID) error
}

type holdCreate struct {
	Quantity   int  `json:"quantity"`
	TTLSeconds *int `json:"ttl_seconds"`
}

type holdBody struct {
	ID        string            `json:"id"`
	SlotID    string            `json:"slot_id"`
	Quantity  int               `json:"quantity"`
	Status    domain.HoldStatus `json:"status"`
	ExpiresAt time.Time         `json:"expires_at"`
	CreatedAt time.Time         `json:"created_at"`
}

type reservationBody struct {
	ID          string                   `json:"id"`
	HoldID      string                   `json:"hold_id"`
	SlotID      string                   `json:"slot_id"`
	Quantity    int                      `json:"quantity"`
	Status      domain.ReservationStatus `json:"status"`
	CreatedAt   time.Time                `json:"created_at"`
	CancelledAt *time.Time               `json:"cancelled_at,omitzero"`
}

func toHoldBody(h domain.Hold) holdBody {
	return holdBody{ID: h.ID.String(), SlotID: h.SlotID.String(), Quantity: h.Quantity,
		Status: h.Status, ExpiresAt: h.ExpiresAt, CreatedAt: h.CreatedAt}
}

func toReservationBody(r domain.Reservation) reservationBody {
	return reservationBody{ID: r.ID.String(), HoldID: r.HoldID.String(), SlotID: r.SlotID.String(),
		Quantity: r.Quantity, Status: r.Status, CreatedAt: r.CreatedAt, CancelledAt: r.CancelledAt}
}

type holdHandlers struct {
	logger  *slog.Logger
	holds   HoldService
	metrics Metrics
}

func (h holdHandlers) register(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/slots/{slotId}/holds", h.route("slotId", h.create))
	mux.HandleFunc("GET /v1/holds/{holdId}", h.route("holdId", h.get))
	mux.HandleFunc("DELETE /v1/holds/{holdId}", h.route("holdId", h.release))
	mux.HandleFunc("POST /v1/holds/{holdId}/confirm", h.route("holdId", h.confirm))
	mux.HandleFunc("GET /v1/reservations/{reservationId}", h.route("reservationId", h.reservation))
	mux.HandleFunc("DELETE /v1/reservations/{reservationId}", h.route("reservationId", h.cancel))
}

// clientCall is one operation of a client on the resource named in the path.
type clientCall func(w http.ResponseWriter, r *http.Request, clientID string, id uuid.UUID) error

// route applies what every hold operation shares: the client role, the path ID
// and the error response.
func (h holdHandlers) route(parameter string, call clientCall) http.HandlerFunc {
	return requireRole(func(w http.ResponseWriter, r *http.Request) {
		id, err := uuid.Parse(r.PathValue(parameter))
		if err != nil {
			writeProblem(w, r, domain.CodeInvalidRequest, parameter+" must be a UUID")
			return
		}
		if err := call(w, r, principal(r.Context()).ClientID, id); err != nil {
			writeError(h.logger, w, r, err)
		}
	}, auth.Client)
}

func (h holdHandlers) create(w http.ResponseWriter, r *http.Request, clientID string, slotID uuid.UUID) error {
	var input holdCreate
	if !decodeJSON(w, r, &input) {
		return nil
	}
	hold, replayed, err := h.holds.Create(r.Context(), clientID, slotID,
		r.Header.Get(idempotencyHeader), domain.NewHold(input))
	h.metrics.CountCreation(replayed, err)
	if err != nil {
		return err
	}
	if replayed {
		w.Header().Set(replayedHeader, "true")
	}
	w.Header().Set("Location", "/v1/holds/"+hold.ID.String())
	writeBody(w, http.StatusCreated, "application/json", toHoldBody(hold))
	return nil
}

func (h holdHandlers) get(w http.ResponseWriter, r *http.Request, clientID string, id uuid.UUID) error {
	hold, err := h.holds.Get(r.Context(), clientID, id)
	if err != nil {
		return err
	}
	writeBody(w, http.StatusOK, "application/json", toHoldBody(hold))
	return nil
}

func (h holdHandlers) release(w http.ResponseWriter, r *http.Request, clientID string, id uuid.UUID) error {
	if err := h.holds.Release(r.Context(), clientID, id); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (h holdHandlers) confirm(w http.ResponseWriter, r *http.Request, clientID string, id uuid.UUID) error {
	reservation, err := h.holds.Confirm(r.Context(), clientID, id)
	if err != nil {
		return err
	}
	writeBody(w, http.StatusOK, "application/json", toReservationBody(reservation))
	return nil
}

func (h holdHandlers) reservation(w http.ResponseWriter, r *http.Request, clientID string, id uuid.UUID) error {
	reservation, err := h.holds.Reservation(r.Context(), clientID, id)
	if err != nil {
		return err
	}
	writeBody(w, http.StatusOK, "application/json", toReservationBody(reservation))
	return nil
}

func (h holdHandlers) cancel(w http.ResponseWriter, r *http.Request, clientID string, id uuid.UUID) error {
	if err := h.holds.Cancel(r.Context(), clientID, id); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
