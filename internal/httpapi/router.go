// Package httpapi exposes the service over HTTP.
package httpapi

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/Morraban-Grid/gorest-grid/internal/domain"
)

const readinessTimeout = 2 * time.Second

// ReadinessChecker reports whether the service can handle traffic.
type ReadinessChecker interface {
	Ready(ctx context.Context) error
}

// Dependencies are the collaborators of the HTTP layer.
type Dependencies struct {
	Logger    *slog.Logger
	Readiness ReadinessChecker
	Keys      Authenticator
	Slots     SlotService
	Holds     HoldService
	Metrics   Metrics // optional
}

// Metrics records what the HTTP layer observes and serves the result.
type Metrics interface {
	ObserveRequest(method, route string, status int, took time.Duration)
	CountCreation(replayed bool, err error)
	Handler() http.Handler
}

type noMetrics struct{}

func (noMetrics) ObserveRequest(string, string, int, time.Duration) {}
func (noMetrics) CountCreation(bool, error)                         {}
func (noMetrics) Handler() http.Handler                             { return http.NotFoundHandler() }

// NewRouter builds the HTTP handler of the service.
func NewRouter(deps Dependencies) http.Handler {
	logger := deps.Logger
	metrics := deps.Metrics
	if metrics == nil {
		metrics = noMetrics{}
	}
	api := http.NewServeMux()
	slotHandlers{logger: logger, slots: deps.Slots}.register(api)
	holdHandlers{logger: logger, holds: deps.Holds, metrics: metrics}.register(api)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeStatus(w, http.StatusOK, `{"status":"ok"}`)
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), readinessTimeout)
		defer cancel()
		if err := deps.Readiness.Ready(ctx); err != nil {
			// The cause is logged, not returned, to avoid leaking internals.
			logger.WarnContext(ctx, "not ready", "error", err)
			writeStatus(w, http.StatusServiceUnavailable, `{"status":"unavailable"}`)
			return
		}
		writeStatus(w, http.StatusOK, `{"status":"ready"}`)
	})
	mux.Handle("GET /metrics", metrics.Handler())
	// Everything under /v1 is authenticated, including unknown routes.
	mux.Handle("/v1/", authenticate(deps.Keys, problemRoutes(api)))

	return withRequestLog(logger, metrics, withRecover(logger, problemRoutes(mux)))
}

// problemRoutes replaces the plain text 404 and 405 answers of ServeMux with
// problem documents (FR-16).
func problemRoutes(mux *http.ServeMux) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler, pattern := mux.Handler(r)
		recordRoute(r.Context(), pattern)
		if pattern != "" {
			mux.ServeHTTP(w, r)
			return
		}
		probe := &discardWriter{header: http.Header{}, status: http.StatusOK}
		handler.ServeHTTP(probe, r)
		switch probe.status {
		case http.StatusNotFound:
			writeProblem(w, r, domain.CodeNotFound, "no such resource")
		case http.StatusMethodNotAllowed:
			w.Header().Set("Allow", probe.header.Get("Allow"))
			writeProblem(w, r, codeMethodNotAllowed, "method not allowed on this resource")
		default: // path cleaning redirects
			handler.ServeHTTP(w, r)
		}
	})
}

type discardWriter struct {
	header http.Header
	status int
}

func (d *discardWriter) Header() http.Header         { return d.header }
func (d *discardWriter) Write(b []byte) (int, error) { return len(b), nil }
func (d *discardWriter) WriteHeader(status int)      { d.status = status }

func writeStatus(w http.ResponseWriter, code int, body string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	// A write error means the client went away; there is nothing left to do.
	_, _ = io.WriteString(w, body)
}
