// Package testsupport holds helpers shared by tests. Production code must not
// import it.
package testsupport

import (
	"context"
	"crypto/rand"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/Morraban-Grid/gorest-grid/internal/store/postgres"
)

var server = sync.OnceValues(func() (string, error) {
	// The container is shared by the tests of one package; testcontainers
	// removes it when the process exits.
	ctx := context.Background()
	container, err := tcpostgres.Run(ctx, "postgres:18-alpine", tcpostgres.BasicWaitStrategies())
	if err != nil {
		return "", err
	}
	return container.ConnectionString(ctx, "sslmode=disable")
})

// NewDatabase returns the URL of an empty, migrated database private to the test.
func NewDatabase(t testing.TB) string {
	t.Helper()
	if testing.Short() {
		t.Skip("integration test")
	}
	base, err := server()
	if err != nil {
		t.Fatalf("start PostgreSQL: %v", err)
	}
	conn, err := pgx.Connect(t.Context(), base)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(context.Background()) }()

	name := "test_" + strings.ToLower(rand.Text())
	if _, err := conn.Exec(t.Context(), "CREATE DATABASE "+pgx.Identifier{name}.Sanitize()); err != nil {
		t.Fatal(err)
	}
	parsed, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	parsed.Path = "/" + name
	if _, err := postgres.Migrate(t.Context(), parsed.String()); err != nil {
		t.Fatal(err)
	}
	return parsed.String()
}

// Clock is a time source that tests move by hand.
type Clock struct {
	mu  sync.Mutex
	now time.Time
}

// NewClock starts a clock at a fixed instant.
func NewClock() *Clock {
	return &Clock{now: time.Date(2030, 1, 1, 12, 0, 0, 0, time.UTC)}
}

// Now returns the current instant.
func (c *Clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

// Advance moves the clock forward.
func (c *Clock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

// AssertInvariants fails the test if the counters of any slot disagree with its
// rows or exceed its capacity.
func AssertInvariants(t testing.TB, databaseURL string) {
	t.Helper()
	// t.Context is already cancelled when this runs as a cleanup.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for _, violation := range Violations(ctx, t, databaseURL) {
		t.Errorf("invariant violated on slot %s", violation)
	}
}

// Violations returns the IDs of the slots that break an invariant.
func Violations(ctx context.Context, t testing.TB, databaseURL string) []string {
	t.Helper()
	conn, err := pgx.Connect(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(context.Background()) }()

	rows, err := conn.Query(ctx, `
		SELECT s.id::text FROM slots s
		WHERE s.held <> (SELECT coalesce(sum(quantity), 0) FROM holds
		                 WHERE slot_id = s.id AND status = 'active')
		   OR s.confirmed <> (SELECT coalesce(sum(quantity), 0) FROM reservations
		                      WHERE slot_id = s.id AND status = 'confirmed')
		   OR s.held + s.confirmed > s.capacity`)
	if err != nil {
		t.Fatal(err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return ids
}
