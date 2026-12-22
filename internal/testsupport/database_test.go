package testsupport

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// The invariant helper must be able to fail, or it proves nothing.
func TestViolationsDetectsWrongCounters(t *testing.T) {
	url := NewDatabase(t)
	conn, err := pgx.Connect(t.Context(), url)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(t.Context()) }()

	if _, err := conn.Exec(t.Context(), `INSERT INTO slots (name, capacity) VALUES ('s', 5)`); err != nil {
		t.Fatal(err)
	}
	if got := Violations(t.Context(), t, url); len(got) != 0 {
		t.Fatalf("empty slot reported: %v", got)
	}
	for _, column := range []string{"held", "confirmed"} {
		if _, err := conn.Exec(t.Context(), `UPDATE slots SET held = 0, confirmed = 0`); err != nil {
			t.Fatal(err)
		}
		if _, err := conn.Exec(t.Context(), `UPDATE slots SET `+column+` = 1`); err != nil {
			t.Fatal(err)
		}
		if got := Violations(t.Context(), t, url); len(got) != 1 {
			t.Errorf("wrong %s not detected", column)
		}
	}
}

func TestClock(t *testing.T) {
	clock := NewClock()
	start := clock.Now()
	clock.Advance(time.Minute)
	if got := clock.Now().Sub(start); got != time.Minute {
		t.Errorf("advanced %v", got)
	}
}
