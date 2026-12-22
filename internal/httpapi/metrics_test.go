package httpapi_test

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Morraban-Grid/gorest-grid/internal/auth"
	"github.com/Morraban-Grid/gorest-grid/internal/httpapi"
	"github.com/Morraban-Grid/gorest-grid/internal/metrics"
)

type ready struct{}

func (ready) Ready(context.Context) error { return nil }

type noKeys struct{}

func (noKeys) Authenticate(string) (auth.Principal, bool) { return auth.Principal{}, false }

// TC-67: metrics use route patterns, and neither they nor the logs hold keys.
func TestRouteLabelsAndLogs(t *testing.T) {
	var logs bytes.Buffer
	handler := httpapi.NewRouter(httpapi.Dependencies{
		Logger:    slog.New(slog.NewJSONHandler(&logs, nil)),
		Readiness: ready{},
		Keys:      noKeys{},
		Metrics:   metrics.New(),
	})
	call := func(path string) string {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil)
		req.Header.Set("Authorization", "Bearer very-secret-key")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec.Body.String()
	}
	call("/healthz")
	call("/v1/slots/abc")
	call("/wp-admin")
	body := call("/metrics")

	for _, want := range []string{`route="/healthz",status="200"`, `route="unmatched",status="401"`, `route="unmatched",status="404"`} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %s", want)
		}
	}
	for _, secret := range []string{"very-secret-key", "abc", "wp-admin"} {
		if strings.Contains(body, secret) {
			t.Errorf("metrics contain %q", secret)
		}
	}
	if strings.Contains(logs.String(), "very-secret-key") {
		t.Error("API key was logged")
	}
}
