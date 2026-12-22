package httpapi_test

import (
	"crypto/sha256"
	"encoding/json/v2"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"
	"github.com/getkin/kin-openapi/routers/gorillamux"

	"github.com/Morraban-Grid/gorest-grid/internal/auth"
	"github.com/Morraban-Grid/gorest-grid/internal/httpapi"
	"github.com/Morraban-Grid/gorest-grid/internal/service"
	"github.com/Morraban-Grid/gorest-grid/internal/store/postgres"
	"github.com/Morraban-Grid/gorest-grid/internal/testsupport"
)

const (
	adminKey  = "test-admin-key"
	clientKey = "test-client-key"
	otherKey  = "test-other-key"
)

type api struct {
	t        *testing.T
	handler  http.Handler
	contract routers.Router
	clock    *testsupport.Clock
	database string
	holds    *service.Holds
	second   http.Handler // another instance over the same database
	keys     atomic.Int64
}

// newAPI wires two instances of the real stack on a private database and checks
// the invariants when the test ends.
func newAPI(t *testing.T, options ...postgres.Option) *api {
	t.Helper()
	database := testsupport.NewDatabase(t)
	clock := testsupport.NewClock()
	t.Cleanup(func() { testsupport.AssertInvariants(t, database) })

	keys, err := auth.ParseKeys(fmt.Sprintf("ops:admin:%x,shop:client:%x,rival:client:%x",
		sha256.Sum256([]byte(adminKey)), sha256.Sum256([]byte(clientKey)), sha256.Sum256([]byte(otherKey))))
	if err != nil {
		t.Fatal(err)
	}
	document, err := openapi3.NewLoader().LoadFromFile("../../api/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	document.Servers = nil // match any host
	contract, err := gorillamux.NewRouter(document)
	if err != nil {
		t.Fatal(err)
	}

	a := &api{t: t, contract: contract, clock: clock, database: database}
	instance := func() (http.Handler, *service.Holds) {
		options := append([]postgres.Option{postgres.WithClock(clock.Now)}, options...)
		store, err := postgres.Open(t.Context(), database, options...)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(store.Close)
		holds := service.NewHolds(store)
		return httpapi.NewRouter(httpapi.Dependencies{
			Logger:    slog.New(slog.DiscardHandler),
			Readiness: store,
			Keys:      keys,
			Slots:     service.NewSlots(store),
			Holds:     holds,
		}), holds
	}
	a.handler, a.holds = instance()
	a.second, _ = instance()
	return a
}

type response struct {
	status int
	header http.Header
	body   map[string]any
}

// call sends a request and, for documented operations, validates the response
// against the OpenAPI contract (ADR-006).
func (a *api) call(method, path, key, body string, headers ...string) response {
	a.t.Helper()
	return a.send(a.handler, method, path, key, body, headers...)
}

func (a *api) send(handler http.Handler, method, path, key, body string, headers ...string) response {
	a.t.Helper()
	req := httptest.NewRequestWithContext(a.t.Context(), method, path, strings.NewReader(body))
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	raw := rec.Body.String()

	if route, params, err := a.contract.FindRoute(req); err == nil {
		input := &openapi3filter.ResponseValidationInput{
			RequestValidationInput: &openapi3filter.RequestValidationInput{
				Request: req, PathParams: params, Route: route,
			},
			Status:  rec.Code,
			Header:  rec.Header(),
			Options: &openapi3filter.Options{IncludeResponseStatus: true},
		}
		input.SetBodyBytes([]byte(raw))
		if err := openapi3filter.ValidateResponse(a.t.Context(), input); err != nil {
			a.t.Errorf("%s %s: response breaks the contract: %v\n%s", method, path, err, raw)
		}
	}

	result := response{status: rec.Code, header: rec.Header()}
	if raw != "" {
		if err := json.UnmarshalRead(strings.NewReader(raw), &result.body); err != nil {
			a.t.Errorf("%s %s: invalid JSON: %q", method, path, raw)
		}
	}
	if result.status >= 400 {
		a.assertProblem(result)
	}
	return result
}

// TC-64: every error is a problem document.
func (a *api) assertProblem(r response) {
	a.t.Helper()
	if got := r.header.Get("Content-Type"); got != "application/problem+json" {
		a.t.Errorf("Content-Type = %q", got)
	}
	for _, member := range []string{"type", "title", "status", "code", "request_id"} {
		if r.body[member] == nil {
			a.t.Errorf("problem lacks %q: %v", member, r.body)
		}
	}
	if r.body["status"] != float64(r.status) {
		a.t.Errorf("problem status = %v, response %d", r.body["status"], r.status)
	}
}

func (a *api) expect(r response, status int, code string) {
	a.t.Helper()
	if r.status != status || (code != "" && r.body["code"] != code) {
		a.t.Errorf("got %d %v, want %d %s", r.status, r.body, status, code)
	}
}

// slot creates a slot and returns its ID.
func (a *api) slot(capacity, maxPerClient int, extra ...string) string {
	a.t.Helper()
	r := a.call("POST", "/v1/slots", adminKey, fmt.Sprintf(`{"name":"s","capacity":%d,"max_per_client":%d%s}`,
		capacity, maxPerClient, strings.Join(extra, "")))
	id, ok := r.body["id"].(string)
	if !ok {
		a.t.Fatalf("create slot: %d %v", r.status, r.body)
	}
	return id
}

func (a *api) newKey() string { return fmt.Sprintf("key-%06d", a.keys.Add(1)) }

// hold holds units with a fresh idempotency key.
func (a *api) hold(slot, key string, quantity int) response {
	a.t.Helper()
	return a.call("POST", "/v1/slots/"+slot+"/holds", key, fmt.Sprintf(`{"quantity":%d}`, quantity),
		"Idempotency-Key", a.newKey())
}

// mustHold returns the ID of a hold that has to succeed.
func (a *api) mustHold(slot string, quantity int) string {
	a.t.Helper()
	r := a.hold(slot, clientKey, quantity)
	id, ok := r.body["id"].(string)
	if !ok {
		a.t.Fatalf("hold: %d %v", r.status, r.body)
	}
	return id
}

func (a *api) confirm(hold string) response {
	a.t.Helper()
	return a.call("POST", "/v1/holds/"+hold+"/confirm", clientKey, "")
}

// counters checks held, confirmed and available of a slot.
func (a *api) counters(slot string, held, confirmed, available int) {
	a.t.Helper()
	got := a.call("GET", "/v1/slots/"+slot, adminKey, "").body
	if got["held"] != float64(held) || got["confirmed"] != float64(confirmed) || got["available"] != float64(available) {
		a.t.Errorf("held/confirmed/available = %v/%v/%v, want %d/%d/%d",
			got["held"], got["confirmed"], got["available"], held, confirmed, available)
	}
}
