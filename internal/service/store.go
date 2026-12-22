package service

import (
	"context"
	"time"
	"uuid"

	"github.com/Morraban-Grid/gorest-grid/internal/domain"
)

// SlotTx is a transaction that holds the lock of one slot. Overdue holds of
// that slot are already expired, and every write keeps the slot counters.
type SlotTx interface {
	// Now is the instant read after the lock was acquired (ADR-004).
	Now() time.Time
	Slot() domain.Slot
	UpdateSlot(ctx context.Context, slot domain.Slot) error

	// ClientUnits counts a client's live holds and confirmed reservations.
	ClientUnits(ctx context.Context, clientID string) (int, error)
	CreateHold(ctx context.Context, clientID string, quantity int, expiresAt time.Time) (domain.Hold, error)
	Hold(ctx context.Context, id uuid.UUID) (domain.Hold, error)
	ReleaseHold(ctx context.Context, hold domain.Hold) error
	ConfirmHold(ctx context.Context, hold domain.Hold) (domain.Reservation, error)

	Reservation(ctx context.Context, id uuid.UUID) (domain.Reservation, error)
	ReservationByHold(ctx context.Context, holdID uuid.UUID) (domain.Reservation, error)
	CancelReservation(ctx context.Context, reservation domain.Reservation) error
}

// SlotLocker runs fn in a transaction that holds the lock of a slot. It commits
// when fn returns nil and rolls back otherwise.
type SlotLocker interface {
	LockSlot(ctx context.Context, slotID uuid.UUID, fn func(SlotTx) error) error
}

// Claim identifies a request that must take effect only once.
type Claim struct {
	ClientID string
	Key      string
	Hash     []byte
}

// HoldStore is the persistence the hold and reservation use cases need.
type HoldStore interface {
	SlotLocker
	// CreateHoldOnce claims the key and, if it is new, runs fn under the slot
	// lock and remembers its result. Otherwise it returns the remembered hold.
	CreateHoldOnce(ctx context.Context, slotID uuid.UUID, claim Claim,
		fn func(SlotTx) (domain.Hold, error)) (hold domain.Hold, replayed bool, err error)
	// FindHold reads a hold without locking, with the current time.
	FindHold(ctx context.Context, id uuid.UUID) (domain.Hold, time.Time, error)
	FindReservation(ctx context.Context, id uuid.UUID) (domain.Reservation, error)
	// ExpireOverdue expires holds in at most maxSlots unlocked slots.
	ExpireOverdue(ctx context.Context, maxSlots int) (int, error)
	PurgeClaims(ctx context.Context, olderThan time.Duration) (int, error)
}
