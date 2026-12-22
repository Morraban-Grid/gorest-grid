package httpapi_test

import (
	"fmt"
	"maps"
	"net/http"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Morraban-Grid/gorest-grid/internal/store/postgres"
)

const unknownID = "00000000-0000-0000-0000-000000000000"

// TC-10, TC-12, TC-14, TC-19, TC-11.
func TestCreateHold(t *testing.T) {
	a := newAPI(t)
	slot := a.slot(10, 20)
	got := a.hold(slot, clientKey, 3)
	a.expect(got, http.StatusCreated, "")
	if got.body["status"] != "active" || got.body["expires_at"] != "2030-01-01T12:05:00Z" || got.body["slot_id"] != slot {
		t.Errorf("hold = %v", got.body)
	}
	a.counters(slot, 3, 0, 7)

	a.expect(a.hold(slot, clientKey, 8), http.StatusConflict, "insufficient_capacity")
	a.counters(slot, 3, 0, 7)
	a.expect(a.hold(unknownID, clientKey, 1), http.StatusNotFound, "not_found")
	for _, body := range []string{`{"quantity":0}`, `{"quantity":-1}`, `{}`,
		`{"quantity":1,"ttl_seconds":29}`, `{"quantity":1,"ttl_seconds":901}`} {
		r := a.call("POST", "/v1/slots/"+slot+"/holds", clientKey, body, "Idempotency-Key", a.newKey())
		a.expect(r, http.StatusBadRequest, "invalid_request")
	}

	a.expect(a.call("PATCH", "/v1/slots/"+slot, adminKey, `{"status":"closed"}`), http.StatusOK, "")
	a.expect(a.hold(slot, clientKey, 1), http.StatusConflict, "slot_closed")
}

// TC-13: the limit counts live holds and reservations.
func TestClientLimit(t *testing.T) {
	a := newAPI(t)
	slot := a.slot(20, 10)
	a.expect(a.confirm(a.mustHold(slot, 6)), http.StatusOK, "")
	a.expect(a.hold(slot, clientKey, 5), http.StatusConflict, "client_limit_exceeded")
	a.expect(a.hold(slot, clientKey, 4), http.StatusCreated, "")
	a.expect(a.hold(slot, otherKey, 10), http.StatusCreated, "")
}

// TC-15, TC-16, TC-39: a slot with a start.
func TestSlotStart(t *testing.T) {
	a := newAPI(t)
	slot := a.slot(10, 10, `,"starts_at":"2030-01-01T12:01:00Z"`)
	hold := a.hold(slot, clientKey, 1)
	if hold.body["expires_at"] != "2030-01-01T12:01:00Z" {
		t.Errorf("expires_at = %v, want the start", hold.body["expires_at"])
	}
	reservation := a.confirm(hold.body["id"].(string))
	a.clock.Advance(time.Minute)
	a.expect(a.hold(slot, clientKey, 1), http.StatusConflict, "slot_started")
	path := fmt.Sprintf("/v1/reservations/%s", reservation.body["id"])
	a.expect(a.call("DELETE", path, clientKey, ""), http.StatusConflict, "slot_started")
	a.counters(slot, 0, 1, 9)
}

// TC-17, TC-18, TC-32, TC-37, TC-40: expiry without any sweeper.
func TestExpiry(t *testing.T) {
	a := newAPI(t)
	slot := a.slot(2, 10)
	hold := a.mustHold(slot, 2)

	a.clock.Advance(5*time.Minute - time.Microsecond)
	a.expect(a.hold(slot, otherKey, 1), http.StatusConflict, "insufficient_capacity")
	a.clock.Advance(time.Microsecond)
	if got := a.call("GET", "/v1/holds/"+hold, clientKey, ""); got.body["status"] != "expired" {
		t.Errorf("status = %v", got.body["status"])
	}
	a.expect(a.confirm(hold), http.StatusGone, "hold_expired")
	a.expect(a.call("DELETE", "/v1/holds/"+hold, clientKey, ""), http.StatusNoContent, "")
	a.expect(a.hold(slot, otherKey, 2), http.StatusCreated, "")
	a.expect(a.confirm(hold), http.StatusGone, "hold_expired")
	a.counters(slot, 2, 0, 0)
}

// TC-30, TC-31, TC-34, TC-36, TC-38, TC-42.
func TestConfirmAndCancel(t *testing.T) {
	a := newAPI(t)
	slot := a.slot(10, 10)
	hold := a.mustHold(slot, 4)
	a.expect(a.call("PATCH", "/v1/slots/"+slot, adminKey, `{"status":"closed"}`), http.StatusOK, "")

	first := a.confirm(hold)
	a.expect(first, http.StatusOK, "")
	if first.body["status"] != "confirmed" || first.body["hold_id"] != hold {
		t.Errorf("reservation = %v", first.body)
	}
	a.counters(slot, 0, 4, 6)
	if second := a.confirm(hold); !maps.Equal(first.body, second.body) {
		t.Errorf("second confirm = %v", second.body)
	}
	if got := a.call("GET", "/v1/holds/"+hold, clientKey, ""); got.body["status"] != "confirmed" {
		t.Errorf("hold = %v", got.body)
	}
	a.expect(a.call("DELETE", "/v1/holds/"+hold, clientKey, ""), http.StatusConflict, "hold_confirmed")

	path := fmt.Sprintf("/v1/reservations/%s", first.body["id"])
	a.expect(a.call("GET", path, clientKey, ""), http.StatusOK, "")
	for range 2 {
		a.expect(a.call("DELETE", path, clientKey, ""), http.StatusNoContent, "")
	}
	a.counters(slot, 0, 0, 10)
	cancelled := a.confirm(hold)
	if cancelled.status != http.StatusOK || cancelled.body["status"] != "cancelled" || cancelled.body["cancelled_at"] == nil {
		t.Errorf("confirm after cancel = %d %v", cancelled.status, cancelled.body)
	}
	a.counters(slot, 0, 0, 10)
}

// TC-33, TC-35.
func TestRelease(t *testing.T) {
	a := newAPI(t)
	slot := a.slot(10, 10)
	hold := a.mustHold(slot, 4)
	a.mustHold(slot, 1)
	for range 2 {
		a.expect(a.call("DELETE", "/v1/holds/"+hold, clientKey, ""), http.StatusNoContent, "")
	}
	a.counters(slot, 1, 0, 9)
	a.expect(a.confirm(hold), http.StatusConflict, "hold_released")
}

// TC-61, TC-62: other clients and roles.
func TestOwnership(t *testing.T) {
	a := newAPI(t)
	slot := a.slot(10, 10)
	hold := a.mustHold(slot, 1)
	reservation := fmt.Sprintf("/v1/reservations/%s", a.confirm(a.mustHold(slot, 1)).body["id"])
	for _, request := range [][2]string{
		{"GET", "/v1/holds/" + hold}, {"DELETE", "/v1/holds/" + hold}, {"POST", "/v1/holds/" + hold + "/confirm"},
		{"GET", reservation}, {"DELETE", reservation},
	} {
		a.expect(a.call(request[0], request[1], otherKey, ""), http.StatusNotFound, "not_found")
		a.expect(a.call(request[0], request[1], adminKey, ""), http.StatusForbidden, "forbidden")
	}
	a.expect(a.hold(slot, adminKey, 1), http.StatusForbidden, "forbidden")
	a.expect(a.call("PATCH", "/v1/slots/"+slot, clientKey, `{"name":"x"}`), http.StatusForbidden, "forbidden")
	a.expect(a.call("GET", "/v1/holds/nope", clientKey, ""), http.StatusBadRequest, "invalid_request")
	a.expect(a.call("GET", "/v1/holds/"+unknownID, clientKey, ""), http.StatusNotFound, "not_found")
	a.expect(a.call("GET", "/v1/reservations/"+unknownID, clientKey, ""), http.StatusNotFound, "not_found")
	a.counters(slot, 1, 1, 8)
}

// TC-20 to TC-24.
func TestIdempotency(t *testing.T) {
	a := newAPI(t)
	slot, another := a.slot(5, 10), a.slot(5, 10)
	post := func(target, apiKey, idempotencyKey, body string) response {
		headers := []string{"Idempotency-Key", idempotencyKey}
		return a.call("POST", "/v1/slots/"+target+"/holds", apiKey, body, headers...)
	}
	a.expect(a.call("POST", "/v1/slots/"+slot+"/holds", clientKey, `{"quantity":1}`),
		http.StatusBadRequest, "invalid_request")

	first := post(slot, clientKey, "order-0001", `{"quantity":2}`)
	a.expect(first, http.StatusCreated, "")
	a.expect(a.confirm(first.body["id"].(string)), http.StatusOK, "")
	replay := post(slot, clientKey, "order-0001", `{"ttl_seconds":300,"quantity":2}`)
	a.expect(replay, http.StatusCreated, "")
	if !maps.Equal(first.body, replay.body) || replay.header.Get("Idempotent-Replayed") != "true" ||
		first.header.Get("Idempotent-Replayed") != "" {
		t.Errorf("replay = %v, want the original %v", replay.body, first.body)
	}
	a.counters(slot, 0, 2, 3)

	a.expect(post(slot, clientKey, "order-0001", `{"quantity":1}`), http.StatusUnprocessableEntity, "idempotency_key_reused")
	a.expect(post(another, clientKey, "order-0001", `{"quantity":2}`), http.StatusUnprocessableEntity, "idempotency_key_reused")
	other := post(slot, otherKey, "order-0001", `{"quantity":2}`)
	a.expect(other, http.StatusCreated, "")
	if other.body["id"] == first.body["id"] {
		t.Error("clients share a key")
	}

	a.expect(post(slot, clientKey, "order-0002", `{"quantity":2}`), http.StatusConflict, "insufficient_capacity")
	a.expect(a.call("DELETE", fmt.Sprintf("/v1/holds/%s", other.body["id"]), otherKey, ""), http.StatusNoContent, "")
	a.expect(post(slot, clientKey, "order-0002", `{"quantity":2}`), http.StatusCreated, "")
}

// TC-04, TC-05.
func TestResizeSlot(t *testing.T) {
	a := newAPI(t)
	slot := a.slot(10, 10)
	a.expect(a.confirm(a.mustHold(slot, 3)), http.StatusOK, "")
	a.mustHold(slot, 4)
	patch := func(body string) response { return a.call("PATCH", "/v1/slots/"+slot, adminKey, body) }

	a.expect(patch(`{"capacity":6}`), http.StatusConflict, "capacity_conflict")
	a.counters(slot, 4, 3, 3)
	a.clock.Advance(5 * time.Minute)
	got := patch(`{"capacity":3,"name":"renamed"}`)
	a.expect(got, http.StatusOK, "")
	if got.body["capacity"] != 3.0 || got.body["held"] != 0.0 || got.body["available"] != 0.0 || got.body["name"] != "renamed" {
		t.Errorf("updated = %v", got.body)
	}
	for _, body := range []string{`{}`, `{"capacity":0}`, `{"status":"full"}`, `{"max_per_client":2}`} {
		a.expect(patch(body), http.StatusBadRequest, "invalid_request")
	}
	a.expect(a.call("PATCH", "/v1/slots/"+unknownID, adminKey, `{"name":"x"}`), http.StatusNotFound, "not_found")
	a.expect(a.call("PATCH", "/v1/slots/nope", adminKey, `{"name":"x"}`), http.StatusBadRequest, "invalid_request")
}

// TC-25, TC-41: one round of cleanup.
func TestSweep(t *testing.T) {
	a := newAPI(t)
	slot, other := a.slot(10, 10), a.slot(10, 10)
	short := func(target, key string) response {
		return a.call("POST", "/v1/slots/"+target+"/holds", clientKey, `{"quantity":2,"ttl_seconds":30}`,
			"Idempotency-Key", key)
	}
	first := short(slot, "order-0001")
	short(other, "order-0002")
	a.mustHold(slot, 1)

	a.clock.Advance(30 * time.Second)
	expired, purged, err := a.holds.Sweep(t.Context())
	if expired != 2 || purged != 0 || err != nil {
		t.Errorf("Sweep() = %d, %d, %v; want 2, 0, nil", expired, purged, err)
	}
	conn, err := pgx.Connect(t.Context(), a.database)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(t.Context()) }()
	var stored, held int
	if err := conn.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM holds WHERE status = 'expired'),
		(SELECT sum(held) FROM slots)`).Scan(&stored, &held); err != nil {
		t.Fatal(err)
	}
	if stored != 2 || held != 1 {
		t.Errorf("expired rows = %d, held = %d; want 2 and 1", stored, held)
	}

	a.clock.Advance(24 * time.Hour)
	if _, purged, err = a.holds.Sweep(t.Context()); purged != 3 || err != nil {
		t.Errorf("purged = %d, %v; want 3", purged, err)
	}
	again := short(slot, "order-0001")
	a.expect(again, http.StatusCreated, "")
	if again.body["id"] == first.body["id"] {
		t.Error("an old key was replayed")
	}
}

// TC-65: a busy slot answers 503 instead of waiting for ever.
func TestLockTimeout(t *testing.T) {
	a := newAPI(t, postgres.WithTimeouts(200*time.Millisecond, 5*time.Second))
	slot := a.slot(10, 10)
	conn, err := pgx.Connect(t.Context(), a.database)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(t.Context()) }()
	tx, err := conn.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(t.Context(), `SELECT 1 FROM slots FOR UPDATE`); err != nil {
		t.Fatal(err)
	}

	got := a.hold(slot, clientKey, 1)
	a.expect(got, http.StatusServiceUnavailable, "unavailable")
	if got.header.Get("Retry-After") == "" {
		t.Error("missing Retry-After")
	}
	if err := tx.Rollback(t.Context()); err != nil {
		t.Fatal(err)
	}
	a.expect(a.hold(slot, clientKey, 1), http.StatusCreated, "")
}
