package postgres

import (
	"context"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
)

func startDatabase(t *testing.T) (*tcpostgres.PostgresContainer, string) {
	t.Helper()
	if testing.Short() {
		t.Skip("integration test")
	}
	container, err := tcpostgres.Run(t.Context(), "postgres:18-alpine", tcpostgres.BasicWaitStrategies())
	testcontainers.CleanupContainer(t, container)
	if err != nil {
		t.Fatalf("start PostgreSQL: %v", err)
	}
	url, err := container.ConnectionString(t.Context(), "sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	return container, url
}

// TC-66, TC-73: readiness follows the schema and the database.
func TestMigrateAndReady(t *testing.T) {
	container, url := startDatabase(t)
	ctx := t.Context()

	store, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	if err := store.Ready(ctx); err == nil {
		t.Fatal("Ready() before migrating = nil, want error")
	}
	if applied, err := Migrate(ctx, url); err != nil || applied != 1 {
		t.Fatalf("Migrate() = %d, %v; want 1, nil", applied, err)
	}
	if applied, err := Migrate(ctx, url); err != nil || applied != 0 {
		t.Fatalf("second Migrate() = %d, %v; want 0, nil", applied, err)
	}
	if err := store.Ready(ctx); err != nil {
		t.Fatalf("Ready() after migrating = %v", err)
	}

	t.Run("constraints refuse overselling", func(t *testing.T) {
		var id string
		err := store.pool.QueryRow(ctx,
			`INSERT INTO slots (name, capacity) VALUES ('s', 2) RETURNING id`).Scan(&id)
		if err != nil {
			t.Fatal(err)
		}
		for _, update := range []string{
			`UPDATE slots SET held = 3 WHERE id = $1`,
			`UPDATE slots SET held = 2, confirmed = 1 WHERE id = $1`,
			`UPDATE slots SET held = -1 WHERE id = $1`,
		} {
			if _, err := store.pool.Exec(ctx, update, id); err == nil {
				t.Errorf("%s succeeded, want constraint violation", update)
			}
		}
	})

	t.Run("migrations can be reverted and reapplied", func(t *testing.T) {
		db := openSQL(t, url)
		provider, err := newProvider(db)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := provider.DownTo(ctx, 0); err != nil {
			t.Fatalf("down: %v", err)
		}
		if _, err := provider.Up(ctx); err != nil {
			t.Fatalf("up: %v", err)
		}
	})

	t.Run("not ready when the database is down", func(t *testing.T) {
		timeout := 5 * time.Second
		if err := container.Stop(ctx, &timeout); err != nil {
			t.Fatal(err)
		}
		probeCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		if err := store.Ready(probeCtx); err == nil {
			t.Error("Ready() = nil, want error")
		}
	})
}

func TestInvalidURLDoesNotLeakPassword(t *testing.T) {
	const url = "postgres://user:hunter2@localhost:notaport/db"
	_, openErr := Open(t.Context(), url)
	_, migrateErr := Migrate(t.Context(), url)
	for _, err := range []error{openErr, migrateErr} {
		if err == nil || err.Error() != "invalid database URL" {
			t.Errorf("error = %v, want a generic one", err)
		}
	}
}
