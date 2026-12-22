//go:build e2e

// Package test runs end-to-end checks against the containers of compose.yaml.
// It uses its own Compose project and ports, and removes everything afterwards.
package test

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Morraban-Grid/gorest-grid/internal/testsupport"
)

const (
	first       = "http://127.0.0.1:18081"
	second      = "http://127.0.0.1:18082"
	databaseURL = "postgres://gorest:gorest-dev@127.0.0.1:15433/gorest?sslmode=disable"
)

func compose(args ...string) (string, error) {
	cmd := exec.CommandContext(context.Background(), "docker", append([]string{"compose", "-p", "gorest-e2e",
		"-f", "../compose.yaml", "-f", "compose.e2e.yaml"}, args...)...)
	cmd.Env = append(os.Environ(), "GOREST_PORT=18081", "GOREST_PORT_2=18082", "GOREST_DB_PORT=15433",
		"GOREST_DB_PASSWORD=gorest-dev", "GOREST_API_KEYS=", "GOREST_LOG_LEVEL=info")
	out, err := cmd.CombinedOutput()
	if err != nil {
		err = fmt.Errorf("docker compose %v: %w\n%s", args, err, out)
	}
	return string(out), err
}

func mustCompose(t *testing.T, args ...string) string {
	t.Helper()
	out, err := compose(args...)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// TestMain starts from an empty volume, like a fresh clone (TC-73).
func TestMain(m *testing.M) {
	code := func() int {
		defer func() { _, _ = compose("down", "-v") }()
		for _, args := range [][]string{{"down", "-v"}, {"up", "--build", "-d", "--wait"}} {
			if _, err := compose(args...); err != nil {
				fmt.Fprintln(os.Stderr, err)
				return 1
			}
		}
		return m.Run()
	}()
	os.Exit(code)
}

type result struct {
	status int
	body   map[string]any
	raw    string
	err    error
}

var client = &http.Client{Timeout: 20 * time.Second}

func call(method, url, key, body string, headers ...string) result {
	req, err := http.NewRequestWithContext(context.Background(), method, url, strings.NewReader(body))
	if err != nil {
		return result{err: err}
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/json")
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	resp, err := client.Do(req)
	if err != nil {
		return result{err: err}
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	r := result{status: resp.StatusCode, raw: string(raw), err: err}
	_ = json.Unmarshal(raw, &r.body) // plain text for /metrics
	return r
}

func waitFor(t *testing.T, url string, status int) {
	t.Helper()
	var got result
	for range 100 {
		if got = call("GET", url, "", ""); got.status == status {
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatalf("%s: got %d %v, want %d", url, got.status, got.err, status)
}

func createSlot(t *testing.T, capacity int) string {
	t.Helper()
	r := call("POST", first+"/v1/slots", "dev-admin-key",
		fmt.Sprintf(`{"name":"e2e","capacity":%d,"max_per_client":%d}`, capacity, capacity))
	id, ok := r.body["id"].(string)
	if !ok {
		t.Fatalf("create slot: %d %s %v", r.status, r.raw, r.err)
	}
	return id
}

func hold(base, slot, key string) result {
	return call("POST", base+"/v1/slots/"+slot+"/holds", "dev-client-key", `{"quantity":1}`, "Idempotency-Key", key)
}

func assertInvariants(t *testing.T) {
	t.Helper()
	testsupport.AssertInvariants(t, databaseURL)
}

func TestFlow(t *testing.T) {
	slot := createSlot(t, 3)
	held := hold(first, slot, "flow-key-0001")
	if held.status != http.StatusCreated {
		t.Fatalf("hold: %d %s", held.status, held.raw)
	}
	confirmed := call("POST", fmt.Sprintf("%s/v1/holds/%s/confirm", second, held.body["id"]), "dev-client-key", "")
	if confirmed.status != http.StatusOK {
		t.Fatalf("confirm: %d %s", confirmed.status, confirmed.raw)
	}
	cancel := call("DELETE", fmt.Sprintf("%s/v1/reservations/%s", first, confirmed.body["id"]), "dev-client-key", "")
	if cancel.status != http.StatusNoContent {
		t.Fatalf("cancel: %d %s", cancel.status, cancel.raw)
	}
	assertInvariants(t)
}

// TC-58: one instance is killed under load. Every request that got no answer is
// retried with its key, and each key must end up with exactly one hold.
func TestKillInstanceUnderLoad(t *testing.T) {
	const requests = 1500
	slot := createSlot(t, requests)

	var next, answered atomic.Int64
	ids := make([]string, requests)
	var wg sync.WaitGroup
	for range 30 {
		wg.Go(func() {
			for {
				i := int(next.Add(1)) - 1
				if i >= requests {
					return
				}
				base := first
				if i%2 == 1 {
					base = second
				}
				if r := hold(base, slot, fmt.Sprintf("kill-key-%06d", i)); r.status == http.StatusCreated {
					ids[i], _ = r.body["id"].(string)
					answered.Add(1)
				}
			}
		})
	}
	for answered.Load() < requests/5 {
		time.Sleep(5 * time.Millisecond)
	}
	mustCompose(t, "kill", "-s", "SIGKILL", "api")
	wg.Wait()

	lost := 0
	for i := range ids {
		if ids[i] != "" {
			continue
		}
		lost++
		r := hold(second, slot, fmt.Sprintf("kill-key-%06d", i))
		if r.status != http.StatusCreated {
			t.Fatalf("retry %d: %d %s %v", i, r.status, r.raw, r.err)
		}
		ids[i], _ = r.body["id"].(string)
	}
	if lost == 0 {
		t.Fatal("the instance was killed too late to prove anything")
	}
	t.Logf("requests retried after the kill: %d", lost)

	distinct := map[string]bool{}
	for _, id := range ids {
		distinct[id] = true
	}
	got := call("GET", second+"/v1/slots/"+slot, "dev-client-key", "")
	if len(distinct) != requests || got.body["held"] != float64(requests) {
		t.Errorf("distinct holds = %d, held = %v, want %d", len(distinct), got.body["held"], requests)
	}
	assertInvariants(t)

	mustCompose(t, "start", "api")
	waitFor(t, first+"/readyz", http.StatusOK)
}

// TC-66.
func TestDatabaseDown(t *testing.T) {
	mustCompose(t, "stop", "db")
	defer func() {
		mustCompose(t, "start", "db")
		waitFor(t, first+"/readyz", http.StatusOK)
	}()
	waitFor(t, first+"/readyz", http.StatusServiceUnavailable)
	if r := call("GET", first+"/healthz", "", ""); r.status != http.StatusOK {
		t.Errorf("healthz = %d", r.status)
	}
	if r := call("GET", first+"/v1/slots", "dev-client-key", ""); r.status != http.StatusServiceUnavailable {
		t.Errorf("API = %d %s, want 503", r.status, r.raw)
	}
}

// TC-67.
func TestMetricsAndLogs(t *testing.T) {
	slot := createSlot(t, 1)
	hold(first, slot, "metrics-key-01")
	metrics := call("GET", first+"/metrics", "", "").raw
	for _, series := range []string{"http_requests_total", "http_request_duration_seconds_bucket",
		`holds_total{outcome="created"}`, "holds_expired_total", "db_pool_connections"} {
		if !strings.Contains(metrics, series) {
			t.Errorf("missing %s", series)
		}
	}
	logs := mustCompose(t, "logs", "api", "api2")
	if !strings.Contains(logs, `"msg":"request"`) || strings.Contains(logs, "dev-client-key") || strings.Contains(logs, "dev-admin-key") {
		t.Error("request logs are missing or contain API keys")
	}
}

// TC-68 and TC-72: a non-root process that stops cleanly and in time. The
// draining of requests in flight is covered by the server unit test.
func TestShutdownAndUser(t *testing.T) {
	container := strings.TrimSpace(mustCompose(t, "ps", "-q", "api2"))
	start := time.Now()
	mustCompose(t, "stop", "api2")
	if took := time.Since(start); took > 15*time.Second {
		t.Errorf("stop took %v", took)
	}
	out, err := exec.CommandContext(t.Context(), "docker", "inspect", "-f", "{{.State.ExitCode}} {{.Config.User}}", container).Output()
	if err != nil || strings.TrimSpace(string(out)) != "0 nonroot:nonroot" {
		t.Errorf("exit code and user = %q, %v", out, err)
	}
	mustCompose(t, "start", "api2")
	waitFor(t, second+"/readyz", http.StatusOK)
}
