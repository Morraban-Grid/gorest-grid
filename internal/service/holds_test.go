package service

import (
	"context"
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/Morraban-Grid/gorest-grid/internal/domain"
)

var instant = time.Date(2030, 1, 1, 12, 0, 0, 0, time.UTC)

// fakeTx records writes. Real persistence is covered by the API tests.
type fakeTx struct {
	slot        domain.Slot
	hold        domain.Hold
	reservation domain.Reservation
	used        int
	err         error
	writes      []string
}

func (f *fakeTx) write(name string) error { f.writes = append(f.writes, name); return f.err }

func (f *fakeTx) Now() time.Time    { return instant }
func (f *fakeTx) Slot() domain.Slot { return f.slot }
func (f *fakeTx) UpdateSlot(context.Context, domain.Slot) error {
	return f.write("update")
}
func (f *fakeTx) ClientUnits(context.Context, string) (int, error) { return f.used, f.err }
func (f *fakeTx) CreateHold(_ context.Context, client string, quantity int, expires time.Time) (domain.Hold, error) {
	return domain.Hold{ClientID: client, Quantity: quantity, ExpiresAt: expires}, f.write("create")
}
func (f *fakeTx) Hold(context.Context, uuid.UUID) (domain.Hold, error) { return f.hold, f.err }
func (f *fakeTx) ReleaseHold(context.Context, domain.Hold) error       { return f.write("release") }
func (f *fakeTx) ConfirmHold(context.Context, domain.Hold) (domain.Reservation, error) {
	return f.reservation, f.write("confirm")
}
func (f *fakeTx) Reservation(context.Context, uuid.UUID) (domain.Reservation, error) {
	return f.reservation, f.err
}
func (f *fakeTx) ReservationByHold(context.Context, uuid.UUID) (domain.Reservation, error) {
	return f.reservation, f.err
}
func (f *fakeTx) CancelReservation(context.Context, domain.Reservation) error {
	return f.write("cancel")
}

func (f *fakeStore) LockSlot(_ context.Context, _ uuid.UUID, fn func(SlotTx) error) error {
	return fn(f.fakeTx)
}

func (f *fakeStore) CreateHoldOnce(_ context.Context, _ uuid.UUID, claim Claim,
	fn func(SlotTx) (domain.Hold, error)) (domain.Hold, bool, error) {
	f.claims = append(f.claims, claim)
	hold, err := fn(f.fakeTx)
	return hold, false, err
}

func (f *fakeStore) FindHold(context.Context, uuid.UUID) (domain.Hold, time.Time, error) {
	return f.fakeTx.hold, instant, f.err
}

func (f *fakeStore) FindReservation(context.Context, uuid.UUID) (domain.Reservation, error) {
	return f.fakeTx.reservation, f.err
}

func (f *fakeStore) ExpireOverdue(context.Context, int) (int, error) { return 2, f.err }

func (f *fakeStore) PurgeClaims(context.Context, time.Duration) (int, error) { return 3, f.err }

func newFake() *fakeStore {
	return &fakeStore{fakeTx: &fakeTx{
		slot:        domain.Slot{Capacity: 10, MaxPerClient: 5, Status: domain.SlotOpen},
		hold:        domain.Hold{ClientID: "me", Status: domain.HoldActive, ExpiresAt: instant.Add(time.Minute)},
		reservation: domain.Reservation{ClientID: "me", Status: domain.ReservationConfirmed},
	}}
}

func TestCreateHold(t *testing.T) {
	store := newFake()
	holds := NewHolds(store)
	create := func(key string, quantity int) (domain.Hold, error) {
		hold, _, err := holds.Create(t.Context(), "me", uuid.Nil(), key, domain.NewHold{Quantity: quantity})
		return hold, err
	}
	hold, err := create("key-0001", 2)
	if err != nil || hold.Quantity != 2 || !hold.ExpiresAt.Equal(instant.Add(5*time.Minute)) {
		t.Fatalf("Create() = %+v, %v", hold, err)
	}
	for _, key := range []string{"", "short", "ñandú-key", "tab\tkey-1", string(make([]byte, 129))} {
		if _, err := create(key, 1); err == nil {
			t.Errorf("key %q accepted", key)
		}
	}
	if _, err := create("key-0002", 0); err == nil {
		t.Error("zero quantity accepted")
	}
	if _, err := create("key-0003", 6); !errors.Is(err, &domain.Error{Code: domain.CodeClientLimitExceeded}) {
		t.Errorf("over the limit = %v", err)
	}
	if got := len(store.fakeTx.writes); got != 1 {
		t.Errorf("writes = %d, want 1", got)
	}
	ttl := domain.DefaultTTLSeconds
	_, _, _ = holds.Create(t.Context(), "me", uuid.Nil(), "key-0004", domain.NewHold{Quantity: 2, TTLSeconds: &ttl})
	if string(store.claims[0].Hash) != string(store.claims[len(store.claims)-1].Hash) {
		t.Error("an explicit default TTL must hash like an omitted one")
	}
	store.fakeTx.err = errors.New("boom")
	if _, err := create("key-0005", 1); !errors.Is(err, store.fakeTx.err) {
		t.Errorf("error = %v", err)
	}
}

func TestHoldOperations(t *testing.T) {
	ctx, id := t.Context(), uuid.New()
	run := func(status domain.HoldStatus, client string) (*fakeStore, error, error) {
		store := newFake()
		store.fakeTx.hold.Status = status
		holds := NewHolds(store)
		_, confirmErr := holds.Confirm(ctx, client, id)
		return store, confirmErr, holds.Release(ctx, client, id)
	}
	if store, c, r := run(domain.HoldActive, "me"); c != nil || r != nil || len(store.fakeTx.writes) != 2 {
		t.Errorf("active: %v %v %v", c, r, store.fakeTx.writes)
	}
	if store, c, r := run(domain.HoldConfirmed, "me"); c != nil || r == nil || len(store.fakeTx.writes) != 0 {
		t.Errorf("confirmed: %v %v %v", c, r, store.fakeTx.writes)
	}
	if store, c, r := run(domain.HoldReleased, "me"); c == nil || r != nil || len(store.fakeTx.writes) != 0 {
		t.Errorf("released: %v %v %v", c, r, store.fakeTx.writes)
	}
	notFound := domain.NotFound("")
	if _, c, r := run(domain.HoldActive, "other"); !errors.Is(c, notFound) || !errors.Is(r, notFound) {
		t.Errorf("other client: %v %v", c, r)
	}

	store := newFake()
	store.fakeTx.err = errors.New("boom")
	if err := NewHolds(store).Release(ctx, "me", id); !errors.Is(err, store.fakeTx.err) {
		t.Errorf("error = %v", err)
	}
	if got, err := NewHolds(store).Get(ctx, "me", id); err != nil || got.Status != domain.HoldActive {
		t.Errorf("Get() = %+v, %v", got, err)
	}
}

func TestReservations(t *testing.T) {
	ctx, id := t.Context(), uuid.New()
	store := newFake()
	holds := NewHolds(store)
	if _, err := holds.Reservation(ctx, "me", id); err != nil {
		t.Fatal(err)
	}
	if err := holds.Cancel(ctx, "me", id); err != nil || len(store.fakeTx.writes) != 1 {
		t.Errorf("Cancel() = %v %v", err, store.fakeTx.writes)
	}
	if err := holds.Cancel(ctx, "other", id); !errors.Is(err, domain.NotFound("")) {
		t.Errorf("other client = %v", err)
	}
	store.fakeTx.reservation.Status = domain.ReservationCancelled
	if err := holds.Cancel(ctx, "me", id); err != nil || len(store.fakeTx.writes) != 1 {
		t.Errorf("repeated Cancel() = %v", err)
	}
	store.fakeTx.err = errors.New("boom")
	if err := holds.Cancel(ctx, "me", id); !errors.Is(err, store.fakeTx.err) {
		t.Errorf("error = %v", err)
	}
}

func TestUpdateAndSweep(t *testing.T) {
	store := newFake()
	slots := NewSlots(store)
	five, one := 5, 1
	if got, err := slots.Update(t.Context(), uuid.Nil(), domain.SlotUpdate{Capacity: &five}); err != nil || got.Capacity != 5 {
		t.Errorf("Update() = %+v, %v", got, err)
	}
	if _, err := slots.Update(t.Context(), uuid.Nil(), domain.SlotUpdate{}); err == nil {
		t.Error("empty update accepted")
	}
	store.fakeTx.slot.Held = 2
	if _, err := slots.Update(t.Context(), uuid.Nil(), domain.SlotUpdate{Capacity: &one}); err == nil {
		t.Error("BR-08 not enforced")
	}
	expired, purged, err := NewHolds(store).Sweep(t.Context())
	if expired != 2 || purged != 3 || err != nil {
		t.Errorf("Sweep() = %d, %d, %v", expired, purged, err)
	}
}
