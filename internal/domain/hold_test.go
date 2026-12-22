package domain

import (
	"errors"
	"testing"
	"time"
)

var now = time.Date(2030, 1, 1, 12, 0, 0, 0, time.UTC)

func ptr[T any](v T) *T { return &v }

func is(err error, code Code) bool {
	if code == "" {
		return err == nil
	}
	return errors.Is(err, &Error{Code: code})
}

// TC-11: hold validation.
func TestNewHold(t *testing.T) {
	for _, tt := range []struct {
		input NewHold
		ok    bool
	}{
		{NewHold{Quantity: 1}, true},
		{NewHold{Quantity: 1, TTLSeconds: ptr(30)}, true},
		{NewHold{Quantity: 1, TTLSeconds: ptr(900)}, true},
		{NewHold{Quantity: 0}, false},
		{NewHold{Quantity: -1}, false},
		{NewHold{Quantity: MaxUnits + 1}, false},
		{NewHold{Quantity: 1, TTLSeconds: ptr(29)}, false},
		{NewHold{Quantity: 1, TTLSeconds: ptr(901)}, false},
	} {
		if err := tt.input.Validate(); (err == nil) != tt.ok {
			t.Errorf("Validate(%+v) = %v", tt.input, err)
		}
	}
	if (NewHold{}).TTL() != 5*time.Minute || (NewHold{TTLSeconds: ptr(60)}).TTL() != time.Minute {
		t.Error("wrong TTL")
	}
}

// TC-15: expiry, start and the order of the checks.
func TestSlotHoldRules(t *testing.T) {
	start := now.Add(time.Minute)
	slot := Slot{Capacity: 10, Confirmed: 4, MaxPerClient: 5, Status: SlotOpen, StartsAt: &start}
	if got := slot.HoldExpiry(now, 5*time.Minute); !got.Equal(start) {
		t.Errorf("expiry = %v, want the start", got)
	}
	if got := slot.HoldExpiry(now, time.Second); !got.Equal(now.Add(time.Second)) {
		t.Errorf("expiry = %v", got)
	}
	closed := slot
	closed.Status = SlotClosed
	full := slot
	full.Held = 6
	for _, tt := range []struct {
		name     string
		slot     Slot
		quantity int
		used     int
		at       time.Time
		want     Code
	}{
		{"fits", slot, 5, 0, now, ""},
		{"closed wins", closed, 100, 100, start, CodeSlotClosed},
		{"at the start", slot, 1, 0, start, CodeSlotStarted},
		{"client limit", full, 2, 4, now, CodeClientLimitExceeded},
		{"no units", full, 1, 0, now, CodeInsufficientCapacity},
	} {
		if err := tt.slot.CheckHold(tt.quantity, tt.used, tt.at); !is(err, tt.want) {
			t.Errorf("%s: %v, want %q", tt.name, err, tt.want)
		}
	}
}

func TestStateMachines(t *testing.T) {
	hold := Hold{Status: HoldActive, ExpiresAt: now}
	if hold.At(now.Add(-time.Microsecond)).Status != HoldActive || hold.At(now).Status != HoldExpired {
		t.Error("BR-02 boundary")
	}
	if (Hold{Status: HoldReleased, ExpiresAt: now}).At(now).Status != HoldReleased {
		t.Error("only active holds expire")
	}
	for _, tt := range []struct {
		status       HoldStatus
		confirmDone  bool
		confirmError Code
		releaseDone  bool
		releaseError Code
	}{
		{HoldActive, false, "", false, ""},
		{HoldConfirmed, true, "", false, CodeHoldConfirmed},
		{HoldReleased, false, CodeHoldReleased, true, ""},
		{HoldExpired, false, CodeHoldExpired, true, ""},
	} {
		done, err := Hold{Status: tt.status}.Confirm()
		if done != tt.confirmDone || !is(err, tt.confirmError) {
			t.Errorf("confirm %s = %v, %v", tt.status, done, err)
		}
		done, err = Hold{Status: tt.status}.Release()
		if done != tt.releaseDone || !is(err, tt.releaseError) {
			t.Errorf("release %s = %v, %v", tt.status, done, err)
		}
	}
	started := Slot{StartsAt: ptr(now)}
	if done, err := (Reservation{Status: ReservationCancelled}).Cancel(started, now); !done || err != nil {
		t.Error("repeated cancel must succeed")
	}
	if _, err := (Reservation{Status: ReservationConfirmed}).Cancel(started, now); !is(err, CodeSlotStarted) {
		t.Errorf("cancel after start = %v", err)
	}
	if done, err := (Reservation{Status: ReservationConfirmed}).Cancel(Slot{}, now); done || err != nil {
		t.Error("cancel")
	}
}

// TC-04, TC-05: resizing.
func TestSlotUpdate(t *testing.T) {
	for _, u := range []SlotUpdate{
		{}, {Name: ptr("")}, {Capacity: ptr(0)}, {Status: ptr(SlotStatus("full"))},
	} {
		if u.Validate() == nil {
			t.Errorf("%+v accepted", u)
		}
	}
	full := SlotUpdate{Name: ptr("b"), Capacity: ptr(5), Status: ptr(SlotClosed)}
	if err := full.Validate(); err != nil {
		t.Fatal(err)
	}
	got, err := Slot{Name: "a", Capacity: 10, Held: 2, Confirmed: 3}.Apply(full)
	if err != nil || got.Name != "b" || got.Capacity != 5 || got.Status != SlotClosed {
		t.Errorf("Apply() = %+v, %v", got, err)
	}
	if _, err := (Slot{Held: 3, Confirmed: 3}).Apply(full); !is(err, CodeCapacityConflict) {
		t.Errorf("Apply() = %v", err)
	}
}
