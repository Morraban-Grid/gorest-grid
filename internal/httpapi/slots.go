package httpapi

import (
	"context"
	"encoding/base64"
	"log/slog"
	"net/http"
	"strconv"
	"time"
	"uuid"

	"github.com/Morraban-Grid/gorest-grid/internal/auth"
	"github.com/Morraban-Grid/gorest-grid/internal/domain"
	"github.com/Morraban-Grid/gorest-grid/internal/service"
)

// SlotService is what the slot endpoints need.
type SlotService interface {
	Create(ctx context.Context, input domain.NewSlot) (domain.Slot, error)
	Get(ctx context.Context, id uuid.UUID) (domain.Slot, error)
	List(ctx context.Context, query service.SlotQuery) (service.SlotPage, error)
	Update(ctx context.Context, id uuid.UUID, update domain.SlotUpdate) (domain.Slot, error)
}

type slotUpdate struct {
	Name     *string            `json:"name"`
	Capacity *int               `json:"capacity"`
	Status   *domain.SlotStatus `json:"status"`
}

type slotCreate struct {
	Name         string     `json:"name"`
	Capacity     int        `json:"capacity"`
	MaxPerClient *int       `json:"max_per_client"`
	StartsAt     *time.Time `json:"starts_at"`
}

type slotBody struct {
	ID           string            `json:"id"`
	Name         string            `json:"name"`
	Capacity     int               `json:"capacity"`
	Held         int               `json:"held"`
	Confirmed    int               `json:"confirmed"`
	Available    int               `json:"available"`
	MaxPerClient int               `json:"max_per_client"`
	Status       domain.SlotStatus `json:"status"`
	StartsAt     *time.Time        `json:"starts_at,omitzero"`
	CreatedAt    time.Time         `json:"created_at"`
}

type slotList struct {
	Items      []slotBody `json:"items"`
	NextCursor string     `json:"next_cursor,omitempty"`
}

func toSlotBody(s domain.Slot) slotBody {
	return slotBody{
		ID: s.ID.String(), Name: s.Name, Capacity: s.Capacity, Held: s.Held,
		Confirmed: s.Confirmed, Available: s.Available(), MaxPerClient: s.MaxPerClient,
		Status: s.Status, StartsAt: s.StartsAt, CreatedAt: s.CreatedAt,
	}
}

type slotHandlers struct {
	logger *slog.Logger
	slots  SlotService
}

func (h slotHandlers) register(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/slots", requireRole(h.create, auth.Admin))
	mux.HandleFunc("GET /v1/slots", requireRole(h.list, auth.Admin, auth.Client))
	mux.HandleFunc("GET /v1/slots/{slotId}", requireRole(h.get, auth.Admin, auth.Client))
	mux.HandleFunc("PATCH /v1/slots/{slotId}", requireRole(h.update, auth.Admin))
}

func (h slotHandlers) update(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("slotId"))
	if err != nil {
		writeProblem(w, r, domain.CodeInvalidRequest, "slotId must be a UUID")
		return
	}
	var input slotUpdate
	if !decodeJSON(w, r, &input) {
		return
	}
	slot, err := h.slots.Update(r.Context(), id, domain.SlotUpdate(input))
	if err != nil {
		writeError(h.logger, w, r, err)
		return
	}
	writeBody(w, http.StatusOK, "application/json", toSlotBody(slot))
}

func (h slotHandlers) create(w http.ResponseWriter, r *http.Request) {
	var input slotCreate
	if !decodeJSON(w, r, &input) {
		return
	}
	slot, err := h.slots.Create(r.Context(), domain.NewSlot(input))
	if err != nil {
		writeError(h.logger, w, r, err)
		return
	}
	w.Header().Set("Location", "/v1/slots/"+slot.ID.String())
	writeBody(w, http.StatusCreated, "application/json", toSlotBody(slot))
}

func (h slotHandlers) get(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("slotId"))
	if err != nil {
		writeProblem(w, r, domain.CodeInvalidRequest, "slotId must be a UUID")
		return
	}
	slot, err := h.slots.Get(r.Context(), id)
	if err != nil {
		writeError(h.logger, w, r, err)
		return
	}
	writeBody(w, http.StatusOK, "application/json", toSlotBody(slot))
}

func (h slotHandlers) list(w http.ResponseWriter, r *http.Request) {
	query, err := parseSlotQuery(r)
	if err != nil {
		writeError(h.logger, w, r, err)
		return
	}
	page, err := h.slots.List(r.Context(), query)
	if err != nil {
		writeError(h.logger, w, r, err)
		return
	}
	body := slotList{Items: make([]slotBody, 0, len(page.Items))}
	for _, slot := range page.Items {
		body.Items = append(body.Items, toSlotBody(slot))
	}
	if page.Next != nil {
		body.NextCursor = base64.RawURLEncoding.EncodeToString(page.Next[:])
	}
	writeBody(w, http.StatusOK, "application/json", body)
}

func parseSlotQuery(r *http.Request) (service.SlotQuery, error) {
	query := service.SlotQuery{Limit: service.DefaultPageSize}
	values := r.URL.Query()
	if values.Has("limit") {
		limit, err := strconv.Atoi(values.Get("limit"))
		if err != nil {
			return query, domain.Invalid("limit must be an integer")
		}
		query.Limit = limit
	}
	if values.Has("status") {
		status, err := domain.ParseSlotStatus(values.Get("status"))
		if err != nil {
			return query, err
		}
		query.Status = &status
	}
	if values.Has("cursor") {
		raw, err := base64.RawURLEncoding.DecodeString(values.Get("cursor"))
		if err != nil || len(raw) != len(uuid.UUID{}) {
			return query, domain.Invalid("cursor is not valid")
		}
		after := uuid.UUID(raw)
		query.After = &after
	}
	return query, nil
}
