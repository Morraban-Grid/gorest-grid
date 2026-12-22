package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Morraban-Grid/gorest-grid/internal/domain"
)

func TestWriteErrorAndRecover(t *testing.T) {
	logger := slog.New(slog.DiscardHandler)
	tests := []struct {
		name string
		err  error
		want int
	}{
		{"unexpected", errors.New("password=hunter2"), http.StatusInternalServerError},
		{"unmapped code", &domain.Error{Code: "new_code", Detail: "hunter2"}, http.StatusInternalServerError},
		{"unavailable", &domain.Error{Code: domain.CodeUnavailable, Detail: "database unavailable"}, http.StatusServiceUnavailable},
	}
	for _, tt := range tests {
		rec := httptest.NewRecorder()
		writeError(logger, rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil), tt.err)
		if rec.Code != tt.want || strings.Contains(rec.Body.String(), "hunter2") {
			t.Errorf("%s: %d %s", tt.name, rec.Code, rec.Body)
		}
		if tt.want == http.StatusServiceUnavailable && rec.Header().Get("Retry-After") == "" {
			t.Error("missing Retry-After")
		}
	}

	handler := withRecover(logger, http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("boom") }))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/", nil))
	if rec.Code != http.StatusInternalServerError || strings.Contains(rec.Body.String(), "boom") {
		t.Errorf("panic: %d %s", rec.Code, rec.Body)
	}
}
