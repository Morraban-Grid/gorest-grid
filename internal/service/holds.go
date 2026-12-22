package service

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/Morraban-Grid/gorest-grid/internal/domain"
)

const (
	minKeyLength = 8
	maxKeyLength = 128
	// KeyRetention is how long an idempotency key is remembered (FR-07).
	KeyRetention  = 24 * time.Hour
	sweptPerRound = 100
)

// Holds implements holds and reservations. Every operation acts for one client
// and reports other clients' resources as missing (BR-09).
type Holds struct {
	store HoldStore
}

// NewHolds builds the hold use cases.
func NewHolds(store HoldStore) *Holds { return &Holds{store: store} }

// Create holds units of a slot. replayed is true when the key was already used
// for the same request, and then the original hold is returned.
func (h *Holds) Create(ctx context.Context, clientID string, slotID uuid.UUID, key string,
	input domain.NewHold) (hold domain.Hold, replayed bool, err error) {
	if err := validateKey(key); err != nil {
		return domain.Hold{}, false, err
	}
	if err := input.Validate(); err != nil {
		return domain.Hold{}, false, err
	}
	// The hash covers what the request means, so an omitted TTL equals the default.
	hash := sha256.Sum256(fmt.Appendf(nil, "POST /v1/slots/%s/holds quantity=%d ttl=%s",
		slotID, input.Quantity, input.TTL()))
	claim := Claim{ClientID: clientID, Key: key, Hash: hash[:]}

	return h.store.CreateHoldOnce(ctx, slotID, claim, func(tx SlotTx) (domain.Hold, error) {
		used, err := tx.ClientUnits(ctx, clientID)
		if err != nil {
			return domain.Hold{}, err
		}
		slot := tx.Slot()
		if err := slot.CheckHold(input.Quantity, used, tx.Now()); err != nil {
			return domain.Hold{}, err
		}
		return tx.CreateHold(ctx, clientID, input.Quantity, slot.HoldExpiry(tx.Now(), input.TTL()))
	})
}

func validateKey(key string) error {
	invalid := len(key) < minKeyLength || len(key) > maxKeyLength
	for i := 0; !invalid && i < len(key); i++ {
		invalid = key[i] < ' ' || key[i] > '~'
	}
	if invalid {
		return domain.Invalid(fmt.Sprintf("Idempotency-Key must have %d to %d printable ASCII characters",
			minKeyLength, maxKeyLength))
	}
	return nil
}

// Get returns a hold with its effective status.
func (h *Holds) Get(ctx context.Context, clientID string, id uuid.UUID) (domain.Hold, error) {
	hold, now, err := h.store.FindHold(ctx, id)
	if err == nil && hold.ClientID != clientID {
		err = domain.NotFound("hold not found")
	}
	if err != nil {
		return domain.Hold{}, err
	}
	return hold.At(now), nil
}

// lockHold finds a hold of the client, locks its slot and reads it again.
func (h *Holds) lockHold(ctx context.Context, clientID string, id uuid.UUID,
	fn func(SlotTx, domain.Hold) error) error {
	found, err := h.Get(ctx, clientID, id)
	if err != nil {
		return err
	}
	return h.store.LockSlot(ctx, found.SlotID, func(tx SlotTx) error {
		hold, err := tx.Hold(ctx, id)
		if err != nil {
			return err
		}
		return fn(tx, hold.At(tx.Now()))
	})
}

// Confirm turns a hold into a reservation. Repeating it returns the same one.
func (h *Holds) Confirm(ctx context.Context, clientID string, id uuid.UUID) (domain.Reservation, error) {
	var reservation domain.Reservation
	err := h.lockHold(ctx, clientID, id, func(tx SlotTx, hold domain.Hold) error {
		done, err := hold.Confirm()
		switch {
		case err != nil:
			return err
		case done:
			reservation, err = tx.ReservationByHold(ctx, id)
		default:
			reservation, err = tx.ConfirmHold(ctx, hold)
		}
		return err
	})
	if err != nil {
		return domain.Reservation{}, err
	}
	return reservation, nil
}

// Release returns the units of a hold.
func (h *Holds) Release(ctx context.Context, clientID string, id uuid.UUID) error {
	return h.lockHold(ctx, clientID, id, func(tx SlotTx, hold domain.Hold) error {
		done, err := hold.Release()
		if err != nil || done {
			return err
		}
		return tx.ReleaseHold(ctx, hold)
	})
}

// Reservation returns a reservation of the client.
func (h *Holds) Reservation(ctx context.Context, clientID string, id uuid.UUID) (domain.Reservation, error) {
	reservation, err := h.store.FindReservation(ctx, id)
	if err == nil && reservation.ClientID != clientID {
		err = domain.NotFound("reservation not found")
	}
	if err != nil {
		return domain.Reservation{}, err
	}
	return reservation, nil
}

// Cancel cancels a reservation and returns its units.
func (h *Holds) Cancel(ctx context.Context, clientID string, id uuid.UUID) error {
	found, err := h.Reservation(ctx, clientID, id)
	if err != nil {
		return err
	}
	return h.store.LockSlot(ctx, found.SlotID, func(tx SlotTx) error {
		reservation, err := tx.Reservation(ctx, id)
		if err != nil {
			return err
		}
		done, err := reservation.Cancel(tx.Slot(), tx.Now())
		if err != nil || done {
			return err
		}
		return tx.CancelReservation(ctx, reservation)
	})
}

// Sweep does one round of background cleanup (FR-13).
func (h *Holds) Sweep(ctx context.Context) (expired, purged int, err error) {
	expired, expireErr := h.store.ExpireOverdue(ctx, sweptPerRound)
	purged, purgeErr := h.store.PurgeClaims(ctx, KeyRetention)
	return expired, purged, errors.Join(expireErr, purgeErr)
}
