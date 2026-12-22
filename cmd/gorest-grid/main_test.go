package main

import (
	"context"
	"testing"
)

func TestRun(t *testing.T) {
	env := func(values map[string]string) func(string) string {
		return func(key string) string { return values[key] }
	}
	url := map[string]string{"GOREST_DATABASE_URL": "postgres://localhost:1/db", "GOREST_HTTP_ADDR": "127.0.0.1:0"}

	for _, args := range [][]string{nil, {"dance"}, {"serve", "extra"}} {
		if err := run(t.Context(), args, env(url)); err == nil {
			t.Errorf("run(%q) = nil, want usage error", args)
		}
	}
	if err := run(t.Context(), []string{"serve"}, env(nil)); err == nil {
		t.Error("run without configuration = nil, want error")
	}

	// The server starts without a database and stops when the context ends.
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := run(ctx, []string{"serve"}, env(url)); err != nil {
		t.Errorf("run(serve) = %v", err)
	}
}
