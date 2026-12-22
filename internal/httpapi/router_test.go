package httpapi

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type readinessFunc func(context.Context) error

func (f readinessFunc) Ready(ctx context.Context) error { return f(ctx) }

func TestProbes(t *testing.T) {
	down := errors.New("secret-host unreachable")
	tests := []struct {
		name string
		path string
		err  error
		want int
	}{
		{"healthz with database down", "/healthz", down, http.StatusOK},
		{"readyz when ready", "/readyz", nil, http.StatusOK},
		{"readyz with database down", "/readyz", down, http.StatusServiceUnavailable},
		{"unknown route", "/nope", nil, http.StatusNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			router := NewRouter(Dependencies{
				Logger:    slog.New(slog.DiscardHandler),
				Readiness: readinessFunc(func(context.Context) error { return tt.err }),
			})
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, tt.path, nil))

			if rec.Code != tt.want {
				t.Errorf("status = %d, want %d", rec.Code, tt.want)
			}
			if strings.Contains(rec.Body.String(), "secret-host") {
				t.Errorf("response leaks the error: %s", rec.Body)
			}
		})
	}
}

func TestRequestLog(t *testing.T) {
	var logs bytes.Buffer
	router := NewRouter(Dependencies{Logger: slog.New(slog.NewJSONHandler(&logs, nil))})

	for _, tt := range []struct {
		sent     string
		accepted bool
	}{
		{"abc-123", true},
		{"bad id\n", false},
		{"", false},
	} {
		logs.Reset()
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/nope", nil)
		req.Header.Set(requestIDHeader, tt.sent)
		req.Header.Set("Authorization", "Bearer top-secret")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		got := rec.Header().Get(requestIDHeader)
		if got == "" || (got == tt.sent) != tt.accepted {
			t.Errorf("sent %q: response ID = %q", tt.sent, got)
		}
		if !strings.Contains(logs.String(), got) || !strings.Contains(logs.String(), `"status":404`) {
			t.Errorf("unexpected log line: %s", logs.String())
		}
		if strings.Contains(logs.String(), "top-secret") {
			t.Error("API key was logged")
		}
	}
}
