package httpapi

import (
	"context"
	"crypto/rand"
	"log/slog"
	"net/http"
	"regexp"
	"runtime/debug"
	"strings"
	"time"
)

const requestIDHeader = "X-Request-ID"

// validRequestID restricts caller-supplied IDs so they are safe to log and echo.
var validRequestID = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

// Unwrap lets http.ResponseController reach the underlying writer.
func (r *statusRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

type routeKey struct{}

// recordRoute remembers the matched route pattern. The innermost mux wins. The
// "/v1/" prefix alone is not a route.
func recordRoute(ctx context.Context, pattern string) {
	if route, ok := ctx.Value(routeKey{}).(*string); ok {
		if pattern == "/v1/" {
			pattern = ""
		}
		*route = pattern
	}
}

func withRequestLog(logger *slog.Logger, metrics Metrics, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		id := r.Header.Get(requestIDHeader)
		if !validRequestID.MatchString(id) {
			id = rand.Text()
		}
		w.Header().Set(requestIDHeader, id)

		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		var route string
		ctx := context.WithValue(r.Context(), requestIDKey{}, id)
		next.ServeHTTP(rec, r.WithContext(context.WithValue(ctx, routeKey{}, &route)))
		took := time.Since(start)
		// Patterns look like "GET /path"; the method is a label of its own.
		if _, path, found := strings.Cut(route, " "); found {
			route = path
		}
		metrics.ObserveRequest(r.Method, route, rec.status, took)

		level := slog.LevelInfo
		if r.URL.Path == "/healthz" || r.URL.Path == "/readyz" || r.URL.Path == "/metrics" {
			level = slog.LevelDebug
		}
		// Headers are never logged: they carry API keys.
		logger.Log(r.Context(), level, "request",
			"request_id", id,
			"method", r.Method,
			"path", r.URL.Path,
			"status", rec.status,
			"route", route,
			"duration_ms", took.Milliseconds(),
		)
	})
}

// withRecover turns a panic into a 500 problem instead of a dropped connection.
func withRecover(logger *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if cause := recover(); cause != nil {
				logger.ErrorContext(r.Context(), "panic", "request_id", requestID(r.Context()),
					"cause", cause, "stack", string(debug.Stack()))
				writeProblem(w, r, codeInternal, "")
			}
		}()
		next.ServeHTTP(w, r)
	})
}
