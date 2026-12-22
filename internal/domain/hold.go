package domain

import (
	"fmt"
	"time"
	"uuid"
)

// Limits of a hold lifetime, in seconds (FR-05).
const (
	MinTTLSeconds     = 30
	MaxTTLSeconds     = 900
	DefaultTTLSeconds = 300
)

// HoldStatus is the state of a hold.
type HoldStatus string

// Hold statuses.
const (
	HoldActive    HoldStatus = "active"
	HoldConfirmed HoldStatus = "confirmed"
	HoldReleased  HoldStatus = "released"
	HoldExpired   HoldStatus = "expired"
)

// Hold takes units of a slot for a limited time.
type Hold struct {
	ID        uuid.UUID
	SlotID    uuid.UUID
	ClientID  string
	Quantity  int
	Status    HoldStatus
	ExpiresAt time.Time
	CreatedAt time.Time
}

// At returns the hold as seen at now: an overdue active hold is expired (BR-02).
func (h Hold) At(now time.Time) Hold {
	if h.Status == HoldActive && !now.Before(h.ExpiresAt) {
		h.Status = HoldExpired
	}
	return h
}

// Confirm says what confirming means for this hold: done is true when it was
// already confirmed. Call it on the value returned by At.
func (h Hold) Confirm() (done bool, err error) {
	switch h.Status {
	case HoldActive:
		return false, nil
	case HoldConfirmed:
		return true, nil
	case HoldReleased:
		return false, &Error{Code: CodeHoldReleased, Detail: "the hold was released"}
	}
	return false, &Error{Code: CodeHoldExpired, Detail: "the hold expired"}
}

// Release says what releasing means for this hold: done is true when there is
// nothing left to free.
func (h Hold) Release() (done bool, err error) {
	switch h.Status {
	case HoldActive:
		return false, nil
	case HoldConfirmed:
		return false, &Error{Code: CodeHoldConfirmed, Detail: "a confirmed hold cannot be released; cancel the reservation"}
	}
	return true, nil
}

// NewHold is the input to create a hold. A nil TTLSeconds takes the default.
type NewHold struct {
	Quantity   int
	TTLSeconds *int
}

// Validate checks FR-05.
func (n NewHold) Validate() error {
	if err := validateUnits("quantity", n.Quantity); err != nil {
		return err
	}
	if n.TTLSeconds != nil && (*n.TTLSeconds < MinTTLSeconds || *n.TTLSeconds > MaxTTLSeconds) {
		return Invalid(fmt.Sprintf("ttl_seconds must be between %d and %d", MinTTLSeconds, MaxTTLSeconds))
	}
	return nil
}

// TTL returns the requested lifetime.
func (n NewHold) TTL() time.Duration {
	if n.TTLSeconds == nil {
		return DefaultTTLSeconds * time.Second
	}
	return time.Duration(*n.TTLSeconds) * time.Second
}

// ReservationStatus is the state of a reservation.
type ReservationStatus string

// Reservation statuses.
const (
	ReservationConfirmed ReservationStatus = "confirmed"
	ReservationCancelled ReservationStatus = "cancelled"
)

// Reservation is a confirmed hold.
type Reservation struct {
	ID          uuid.UUID
	HoldID      uuid.UUID
	SlotID      uuid.UUID
	ClientID    string
	Quantity    int
	Status      ReservationStatus
	CreatedAt   time.Time
	CancelledAt *time.Time
}

// Cancel says what cancelling means at now: done is true when it was already
// cancelled. A reservation cannot be cancelled once its slot started (BR-07).
func (r Reservation) Cancel(slot Slot, now time.Time) (done bool, err error) {
	if r.Status == ReservationCancelled {
		return true, nil
	}
	if slot.Started(now) {
		return false, &Error{Code: CodeSlotStarted, Detail: "the slot has already started"}
	}
	return false, nil
}
