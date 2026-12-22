package httpapi_test

import (
	"fmt"
	"maps"
	"math/rand/v2"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Morraban-Grid/gorest-grid/internal/store/postgres"
)

// These tests race requests against two instances (NFR-01). Timeouts are long
// so that queueing on a lock is not reported as unavailability.
func newRacingAPI(t *testing.T) *api {
	t.Helper()
	return newAPI(t, postgres.WithTimeouts(time.Minute, time.Minute))
}

// race starts n calls at the same moment, alternating between the instances.
func (a *api) race(n int, call func(i int, instance http.Handler) response) []response {
	results := make([]response, n)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range n {
		instance := a.handler
		if i%2 == 1 {
			instance = a.second
		}
		wg.Go(func() {
			<-start
			results[i] = call(i, instance)
		})
	}
	close(start)
	wg.Wait()
	return results
}

func (a *api) holdOn(instance http.Handler, slot, apiKey, idempotencyKey string, quantity int) response {
	return a.send(instance, "POST", "/v1/slots/"+slot+"/holds", apiKey,
		fmt.Sprintf(`{"quantity":%d}`, quantity), "Idempotency-Key", idempotencyKey)
}

func countByStatus(results []response) map[int]int {
	counts := map[int]int{}
	for _, r := range results {
		counts[r.status]++
	}
	return counts
}

// TC-50.
func TestConcurrencyNoOversell(t *testing.T) {
	a := newRacingAPI(t)
	slot := a.slot(100, 100)
	results := a.race(1000, func(_ int, instance http.Handler) response {
		return a.holdOn(instance, slot, clientKey, a.newKey(), 1)
	})
	// One client may use at most the capacity here, so either refusal is right.
	if got, want := countByStatus(results), map[int]int{201: 100, 409: 900}; !maps.Equal(got, want) {
		t.Errorf("statuses = %v, want %v", got, want)
	}
	a.counters(slot, 100, 0, 0)
}

// TC-51.
func TestConcurrencyMixedQuantities(t *testing.T) {
	a := newRacingAPI(t)
	slot := a.slot(50, 50)
	results := a.race(200, func(i int, instance http.Handler) response {
		key := clientKey
		if i%3 == 0 {
			key = otherKey
		}
		return a.holdOn(instance, slot, key, a.newKey(), 1+i%5)
	})
	units := 0
	for _, r := range results {
		switch r.status {
		case http.StatusCreated:
			units += int(r.body["quantity"].(float64))
		case http.StatusConflict:
		default:
			t.Errorf("status %d %v", r.status, r.body)
		}
	}
	if units > 50 || units < 46 {
		t.Errorf("units held = %d, want 46 to 50", units)
	}
	a.counters(slot, units, 0, 50-units)
}

// TC-52.
func TestConcurrencySameIdempotencyKey(t *testing.T) {
	a := newRacingAPI(t)
	slot := a.slot(10, 10)
	results := a.race(50, func(_ int, instance http.Handler) response {
		return a.holdOn(instance, slot, clientKey, "order-0001", 2)
	})
	for _, r := range results {
		if r.status != http.StatusCreated || !maps.Equal(r.body, results[0].body) {
			t.Errorf("got %d %v", r.status, r.body)
		}
	}
	a.counters(slot, 2, 0, 8)
}

// TC-53.
func TestConcurrencyClientLimit(t *testing.T) {
	a := newRacingAPI(t)
	slot := a.slot(1000, 7)
	results := a.race(100, func(_ int, instance http.Handler) response {
		return a.holdOn(instance, slot, clientKey, a.newKey(), 1)
	})
	if got := countByStatus(results)[http.StatusCreated]; got != 7 {
		t.Errorf("holds = %d, want 7", got)
	}
	a.counters(slot, 7, 0, 993)
}

// TC-54.
func TestConcurrencyConfirm(t *testing.T) {
	a := newRacingAPI(t)
	slot := a.slot(10, 10)
	hold := a.mustHold(slot, 3)
	results := a.race(50, func(_ int, instance http.Handler) response {
		return a.send(instance, "POST", "/v1/holds/"+hold+"/confirm", clientKey, "")
	})
	for _, r := range results {
		if r.status != http.StatusOK || !maps.Equal(r.body, results[0].body) {
			t.Errorf("got %d %v", r.status, r.body)
		}
	}
	a.counters(slot, 0, 3, 7)
}

// TC-55.
func TestConcurrencyConfirmAgainstRelease(t *testing.T) {
	a := newRacingAPI(t)
	slot := a.slot(100, 100)
	confirmed := 0
	for range 30 {
		hold := a.mustHold(slot, 1)
		results := a.race(2, func(i int, instance http.Handler) response {
			if i == 0 {
				return a.send(instance, "POST", "/v1/holds/"+hold+"/confirm", clientKey, "")
			}
			return a.send(instance, "DELETE", "/v1/holds/"+hold, clientKey, "")
		})
		switch confirm, release := results[0].status, results[1].status; {
		case confirm == http.StatusOK && release == http.StatusConflict:
			confirmed++
		case confirm == http.StatusConflict && release == http.StatusNoContent:
		default:
			t.Errorf("confirm = %d, release = %d", confirm, release)
		}
	}
	a.counters(slot, 0, confirmed, 100-confirmed)
}

// TC-56: the unit of an expiring hold goes to exactly one side at most.
func TestConcurrencyConfirmAtExpiry(t *testing.T) {
	a := newRacingAPI(t)
	for range 30 {
		slot := a.slot(1, 1)
		hold := a.mustHold(slot, 1)
		a.clock.Advance(5*time.Minute - time.Microsecond)
		results := a.race(3, func(i int, instance http.Handler) response {
			switch i {
			case 0:
				return a.send(instance, "POST", "/v1/holds/"+hold+"/confirm", clientKey, "")
			case 1:
				return a.holdOn(instance, slot, otherKey, a.newKey(), 1)
			}
			a.clock.Advance(time.Microsecond)
			return response{}
		})
		confirm, rival := results[0].status, results[1].status
		if confirm == http.StatusOK && rival == http.StatusCreated {
			t.Fatal("the same unit was given twice")
		}
		if (confirm != http.StatusOK && confirm != http.StatusGone) ||
			(rival != http.StatusCreated && rival != http.StatusConflict) {
			t.Errorf("confirm = %d, rival = %d", confirm, rival)
		}
	}
}

// TC-57: random operations with two sweepers; no deadlock, invariants hold.
func TestConcurrencyRandomMix(t *testing.T) {
	a := newRacingAPI(t)
	slots := []string{a.slot(8, 5), a.slot(8, 5), a.slot(8, 5)}
	var mu sync.Mutex
	var holds, reservations []string
	pick := func(from *[]string) string {
		mu.Lock()
		defer mu.Unlock()
		if len(*from) == 0 {
			return unknownID
		}
		return (*from)[rand.IntN(len(*from))]
	}
	remember := func(into *[]string, r response) {
		if id, ok := r.body["id"].(string); ok && r.status < 300 {
			mu.Lock()
			defer mu.Unlock()
			*into = append(*into, id)
		}
	}

	stop := make(chan struct{})
	var sweepers sync.WaitGroup
	for range 2 {
		sweepers.Go(func() {
			for {
				select {
				case <-stop:
					return
				case <-time.After(5 * time.Millisecond):
				}
				a.clock.Advance(10 * time.Second)
				if _, _, err := a.holds.Sweep(t.Context()); err != nil {
					t.Errorf("sweep: %v", err)
				}
			}
		})
	}

	results := a.race(24, func(_ int, instance http.Handler) response {
		for range 40 {
			slot := slots[rand.IntN(len(slots))]
			var r response
			switch rand.IntN(6) {
			case 0, 1:
				r = a.holdOn(instance, slot, clientKey, a.newKey(), 1+rand.IntN(3))
				remember(&holds, r)
			case 2:
				r = a.send(instance, "POST", "/v1/holds/"+pick(&holds)+"/confirm", clientKey, "")
				remember(&reservations, r)
			case 3:
				r = a.send(instance, "DELETE", "/v1/holds/"+pick(&holds), clientKey, "")
			case 4:
				r = a.send(instance, "DELETE", "/v1/reservations/"+pick(&reservations), clientKey, "")
			case 5:
				r = a.send(instance, "PATCH", "/v1/slots/"+slot, adminKey,
					fmt.Sprintf(`{"capacity":%d}`, 5+rand.IntN(8)))
			}
			if r.status >= 500 {
				return r
			}
		}
		return response{}
	})
	close(stop)
	sweepers.Wait()
	for _, r := range results {
		if r.status >= 500 {
			t.Errorf("got %d %v", r.status, r.body)
		}
	}

	conn, err := pgx.Connect(t.Context(), a.database)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(t.Context()) }()
	var deadlocks int
	if err := conn.QueryRow(t.Context(),
		`SELECT deadlocks FROM pg_stat_database WHERE datname = current_database()`).Scan(&deadlocks); err != nil {
		t.Fatal(err)
	}
	if deadlocks != 0 {
		t.Errorf("deadlocks = %d", deadlocks) // NFR-06
	}
}
