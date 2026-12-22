package metrics

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Morraban-Grid/gorest-grid/internal/domain"
)

// TC-67: the required series are published with bounded labels.
func TestSeries(t *testing.T) {
	m := New()
	m.WatchPool(func() PoolStats { return PoolStats{Idle: 2, Acquired: 1, Max: 4} })
	m.ObserveRequest("GET", "/v1/slots", 200, time.Millisecond)
	m.ObserveRequest("BREW", "", 405, time.Millisecond)
	m.CountCreation(false, nil)
	m.CountCreation(true, nil)
	m.CountCreation(false, &domain.Error{Code: domain.CodeSlotClosed})
	m.CountCreation(false, errors.New("boom"))
	m.HoldsExpired(3)

	rec := httptest.NewRecorder()
	m.Handler().ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/metrics", nil))
	body := rec.Body.String()
	for _, want := range []string{
		`http_requests_total{method="GET",route="/v1/slots",status="200"} 1`,
		`http_requests_total{method="other",route="unmatched",status="405"} 1`,
		`http_request_duration_seconds_count{method="GET",route="/v1/slots"} 1`,
		`holds_total{outcome="created"} 1`,
		`holds_total{outcome="replayed"} 1`,
		`holds_total{outcome="slot_closed"} 1`,
		`holds_total{outcome="error"} 1`,
		`holds_expired_total 3`,
		`db_pool_connections{state="idle"} 2`,
		`db_pool_connections{state="max"} 4`,
	} {
		if !strings.Contains(body, want+"\n") {
			t.Errorf("missing %s", want)
		}
	}
}
