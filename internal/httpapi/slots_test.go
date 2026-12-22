package httpapi_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

// TC-01: create and read a slot.
func TestCreateAndReadSlot(t *testing.T) {
	a := newAPI(t)
	created := a.call("POST", "/v1/slots", adminKey, `{"name":"Section A","capacity":10}`)
	a.expect(created, http.StatusCreated, "")
	want := map[string]any{"name": "Section A", "capacity": 10.0, "held": 0.0, "confirmed": 0.0,
		"available": 10.0, "max_per_client": 10.0, "status": "open", "created_at": "2030-01-01T12:00:00Z"}
	for key, value := range want {
		if created.body[key] != value {
			t.Errorf("%s = %v, want %v", key, created.body[key], value)
		}
	}
	if _, present := created.body["starts_at"]; present {
		t.Error("starts_at present although unset")
	}

	location := created.header.Get("Location")
	for _, key := range []string{adminKey, clientKey} {
		read := a.call("GET", location, key, "")
		a.expect(read, http.StatusOK, "")
		if read.body["id"] != created.body["id"] {
			t.Errorf("read %v", read.body)
		}
	}

	full := a.call("POST", "/v1/slots", adminKey,
		`{"name":"10:00","capacity":1,"max_per_client":1,"starts_at":"2030-02-01T10:00:00+01:00"}`)
	a.expect(full, http.StatusCreated, "")
	if full.body["starts_at"] != "2030-02-01T09:00:00Z" || full.body["max_per_client"] != 1.0 {
		t.Errorf("body = %v", full.body)
	}
}

// TC-02: invalid slots.
func TestCreateSlotRejectsInvalidBodies(t *testing.T) {
	a := newAPI(t)
	for _, body := range []string{
		`{"name":"a","capacity":0}`,
		`{"name":"a","capacity":1000001}`,
		`{"name":"","capacity":1}`,
		`{"name":"a\u0000","capacity":1}`,
		`{"capacity":1}`,
		`{"name":"a","capacity":1,"color":"red"}`,
		`{"name":"a","Capacity":1}`,
		`{"name":"a","capacity":1,"capacity":2}`,
		`{"name":"a","capacity":1.5}`,
		`{"name":"a","capacity":"1"}`,
		`{"name":"a","capacity":1,"starts_at":"tomorrow"}`,
		`{"name":"a","capacity":1} {}`,
		`[]`,
		``,
	} {
		got := a.call("POST", "/v1/slots", adminKey, body, "Content-Type", "application/json")
		if got.status != http.StatusBadRequest || got.body["code"] != "invalid_request" {
			t.Errorf("body %q: got %d %v", body, got.status, got.body)
		}
	}
}

// TC-03: pagination and status filter.
func TestListSlots(t *testing.T) {
	a := newAPI(t)
	empty := a.call("GET", "/v1/slots", clientKey, "")
	if items, ok := empty.body["items"].([]any); !ok || len(items) != 0 {
		t.Errorf("empty list = %v", empty.body)
	}

	for i := range 27 {
		a.expect(a.call("POST", "/v1/slots", adminKey, fmt.Sprintf(`{"name":"s%d","capacity":1}`, i)),
			http.StatusCreated, "")
	}
	conn, err := pgx.Connect(t.Context(), a.database)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(t.Context()) }()
	if _, err := conn.Exec(t.Context(), `UPDATE slots SET status = 'closed' WHERE name IN ('s0', 's1')`); err != nil {
		t.Fatal(err)
	}

	seen := map[any]bool{}
	pages, cursor := 0, ""
	for {
		path := "/v1/slots?status=open&limit=10"
		if cursor != "" {
			path += "&cursor=" + cursor
		}
		page := a.call("GET", path, clientKey, "")
		a.expect(page, http.StatusOK, "")
		pages++
		for _, item := range page.body["items"].([]any) {
			id := item.(map[string]any)["id"]
			if seen[id] {
				t.Errorf("duplicate %v", id)
			}
			seen[id] = true
		}
		next, more := page.body["next_cursor"].(string)
		if !more || pages > 5 {
			break
		}
		cursor = next
	}
	if pages != 3 || len(seen) != 25 {
		t.Errorf("pages = %d, slots = %d; want 3 and 25", pages, len(seen))
	}
	closed := a.call("GET", "/v1/slots?status=closed", clientKey, "")
	if got := len(closed.body["items"].([]any)); got != 2 {
		t.Errorf("closed = %d, want 2", got)
	}

	for _, query := range []string{"limit=0", "limit=101", "limit=x", "status=full", "status=", "cursor=%21", "cursor=YWI"} {
		a.expect(a.call("GET", "/v1/slots?"+query, clientKey, ""), http.StatusBadRequest, "invalid_request")
	}
}

// TC-06: an overdue hold that was not swept does not count.
func TestReadIgnoresOverdueHolds(t *testing.T) {
	a := newAPI(t)
	id := a.call("POST", "/v1/slots", adminKey, `{"name":"a","capacity":10}`).body["id"]
	conn, err := pgx.Connect(t.Context(), a.database)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(t.Context()) }()
	// Holds have no endpoint yet (M3), so the rows are written directly.
	for _, expires := range []string{"2030-01-01T12:00:00Z", "2030-01-01T12:00:00.000001Z"} {
		if _, err := conn.Exec(t.Context(), `
			WITH h AS (INSERT INTO holds (slot_id, client_id, quantity, expires_at)
			           VALUES ($1, 'shop', 3, $2) RETURNING quantity)
			UPDATE slots SET held = held + h.quantity FROM h WHERE id = $1`, id, expires); err != nil {
			t.Fatal(err)
		}
	}
	path := fmt.Sprintf("/v1/slots/%s", id)
	got := a.call("GET", path, clientKey, "")
	if got.body["held"] != 3.0 || got.body["available"] != 7.0 {
		t.Errorf("at the boundary: %v", got.body)
	}
	a.clock.Advance(1e3) // one microsecond
	got = a.call("GET", path, clientKey, "")
	if got.body["held"] != 0.0 || got.body["available"] != 10.0 {
		t.Errorf("after expiry: %v", got.body)
	}
}

// TC-60, TC-61: authentication and roles.
func TestAuthentication(t *testing.T) {
	a := newAPI(t)
	for _, path := range []string{"/v1/slots", "/v1/nothing"} {
		for _, header := range []string{"", "Bearer wrong", "Basic " + adminKey, adminKey} {
			got := a.call("GET", path, "", "", "Authorization", header)
			a.expect(got, http.StatusUnauthorized, "unauthorized")
			if got.header.Get("WWW-Authenticate") != "Bearer" {
				t.Error("missing WWW-Authenticate")
			}
		}
	}
	a.expect(a.call("GET", "/v1/slots", "", "", "Authorization", "bearer "+clientKey), http.StatusOK, "")
	a.expect(a.call("POST", "/v1/slots", clientKey, `{"name":"a","capacity":1}`), http.StatusForbidden, "forbidden")
}

// TC-63, TC-64: request limits and routing errors.
func TestRequestErrors(t *testing.T) {
	a := newAPI(t)
	big := `{"name":"` + strings.Repeat("a", 17<<10) + `","capacity":1}`
	a.expect(a.call("POST", "/v1/slots", adminKey, big), http.StatusRequestEntityTooLarge, "payload_too_large")
	for _, contentType := range []string{"text/plain", "", "application/json; ="} {
		got := a.call("POST", "/v1/slots", adminKey, `{}`, "Content-Type", contentType)
		a.expect(got, http.StatusUnsupportedMediaType, "unsupported_media_type")
	}
	ok := a.call("POST", "/v1/slots", adminKey, `{"name":"a","capacity":1}`,
		"Content-Type", "application/json; charset=utf-8")
	a.expect(ok, http.StatusCreated, "")

	a.expect(a.call("GET", "/v1/slots/not-a-uuid", adminKey, ""), http.StatusBadRequest, "invalid_request")
	a.expect(a.call("GET", "/v1/slots/00000000-0000-0000-0000-000000000000", adminKey, ""), http.StatusNotFound, "not_found")
	a.expect(a.call("GET", "/v1/nothing", adminKey, ""), http.StatusNotFound, "not_found")
	a.expect(a.call("GET", "/nothing", "", ""), http.StatusNotFound, "not_found")
	got := a.call("DELETE", "/v1/slots", adminKey, "")
	a.expect(got, http.StatusMethodNotAllowed, "method_not_allowed")
	if got.header.Get("Allow") == "" {
		t.Error("missing Allow header")
	}
}
