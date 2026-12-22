package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/Morraban-Grid/gorest-grid/internal/domain"
	"github.com/Morraban-Grid/gorest-grid/internal/service"
)

var _ service.HoldStore = (*Store)(nil)

// bounded limits the time of one operation, including the wait for a pooled
// connection (NFR-07).
func (s *Store) bounded(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, s.statementTimeout)
}

// inTx commits when fn returns nil and rolls back otherwise.
func (s *Store) inTx(ctx context.Context, fn func(context.Context, pgx.Tx) error) error {
	ctx, cancel := s.bounded(ctx)
	defer cancel()
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted},
		func(tx pgx.Tx) error { return fn(ctx, tx) })
	if err != nil {
		return translate(err)
	}
	return nil
}

// LockSlot implements the locking protocol of the design (ADR-002).
func (s *Store) LockSlot(ctx context.Context, slotID uuid.UUID, fn func(service.SlotTx) error) error {
	var expired int
	err := s.inTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		locked, err := s.lock(ctx, tx, slotID)
		if err != nil {
			return err
		}
		expired = locked.expired
		return fn(locked)
	})
	if err == nil {
		s.expiryObserver(expired)
	}
	return err
}

type slotTx struct {
	tx   pgx.Tx
	now  time.Time
	slot domain.Slot

	expired int // holds expired when the lock was taken
}

// lock locks the slot row, reads the time and expires its overdue holds.
func (s *Store) lock(ctx context.Context, tx pgx.Tx, id uuid.UUID) (*slotTx, error) {
	slot, err := scanSlot(tx.QueryRow(ctx, `
		SELECT id, name, capacity, held, confirmed, max_per_client, status, starts_at, created_at
		FROM slots WHERE id = $1 FOR UPDATE`, id.String()))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.NotFound("slot not found")
	}
	if err != nil {
		return nil, fmt.Errorf("lock slot: %w", err)
	}
	// A separate statement: the time must be read after the lock was granted.
	locked := &slotTx{tx: tx, slot: slot}
	if err := tx.QueryRow(ctx, `SELECT coalesce($1::timestamptz, clock_timestamp())`,
		s.fixedTime()).Scan(&locked.now); err != nil {
		return nil, fmt.Errorf("read time: %w", err)
	}
	if locked.expired, err = locked.expireOverdue(ctx); err != nil {
		return nil, err
	}
	return locked, nil
}

// expireOverdue marks overdue holds expired and returns how many there were.
func (t *slotTx) expireOverdue(ctx context.Context) (int, error) {
	var count, units int
	err := t.tx.QueryRow(ctx, `
		WITH expired AS (
			UPDATE holds SET status = 'expired', updated_at = $2
			WHERE slot_id = $1 AND status = 'active' AND expires_at <= $2
			RETURNING quantity)
		SELECT count(*), coalesce(sum(quantity), 0) FROM expired`,
		t.slot.ID.String(), t.now).Scan(&count, &units)
	if err != nil {
		return 0, fmt.Errorf("expire holds: %w", err)
	}
	if units == 0 {
		return 0, nil
	}
	return count, t.addUnits(ctx, -units, 0)
}

// addUnits changes the slot counters; the table constraint rejects overselling.
func (t *slotTx) addUnits(ctx context.Context, held, confirmed int) error {
	if _, err := t.tx.Exec(ctx, `
		UPDATE slots SET held = held + $2, confirmed = confirmed + $3, updated_at = $4 WHERE id = $1`,
		t.slot.ID.String(), held, confirmed, t.now); err != nil {
		return fmt.Errorf("update counters: %w", err)
	}
	t.slot.Held += held
	t.slot.Confirmed += confirmed
	return nil
}

func (t *slotTx) Now() time.Time    { return t.now }
func (t *slotTx) Slot() domain.Slot { return t.slot }

func (t *slotTx) UpdateSlot(ctx context.Context, slot domain.Slot) error {
	if _, err := t.tx.Exec(ctx, `
		UPDATE slots SET name = $2, capacity = $3, status = $4, updated_at = $5 WHERE id = $1`,
		t.slot.ID.String(), slot.Name, slot.Capacity, string(slot.Status), t.now); err != nil {
		return fmt.Errorf("update slot: %w", err)
	}
	t.slot = slot
	return nil
}

func (t *slotTx) ClientUnits(ctx context.Context, clientID string) (int, error) {
	var units int
	err := t.tx.QueryRow(ctx, `
		SELECT (SELECT coalesce(sum(quantity), 0) FROM holds
		        WHERE slot_id = $1 AND client_id = $2 AND status = 'active')
		     + (SELECT coalesce(sum(quantity), 0) FROM reservations
		        WHERE slot_id = $1 AND client_id = $2 AND status = 'confirmed')`,
		t.slot.ID.String(), clientID).Scan(&units)
	if err != nil {
		return 0, fmt.Errorf("count client units: %w", err)
	}
	return units, nil
}

func (t *slotTx) CreateHold(ctx context.Context, clientID string, quantity int, expiresAt time.Time) (domain.Hold, error) {
	hold, err := scanHold(t.tx.QueryRow(ctx, `
		INSERT INTO holds (slot_id, client_id, quantity, expires_at, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $5) RETURNING `+holdColumns,
		t.slot.ID.String(), clientID, quantity, expiresAt, t.now))
	if err != nil {
		return domain.Hold{}, fmt.Errorf("insert hold: %w", err)
	}
	return hold, t.addUnits(ctx, quantity, 0)
}

func (t *slotTx) Hold(ctx context.Context, id uuid.UUID) (domain.Hold, error) {
	return readHold(t.tx.QueryRow(ctx,
		`SELECT `+holdColumns+` FROM holds WHERE id = $1 AND slot_id = $2`, id.String(), t.slot.ID.String()))
}

// setHoldStatus moves an active hold to another state.
func (t *slotTx) setHoldStatus(ctx context.Context, id uuid.UUID, status domain.HoldStatus) error {
	tag, err := t.tx.Exec(ctx,
		`UPDATE holds SET status = $2, updated_at = $3 WHERE id = $1 AND status = 'active'`,
		id.String(), string(status), t.now)
	if err != nil {
		return fmt.Errorf("update hold: %w", err)
	}
	if tag.RowsAffected() != 1 {
		return errors.New("update hold: it is not active")
	}
	return nil
}

func (t *slotTx) ReleaseHold(ctx context.Context, hold domain.Hold) error {
	if err := t.setHoldStatus(ctx, hold.ID, domain.HoldReleased); err != nil {
		return err
	}
	return t.addUnits(ctx, -hold.Quantity, 0)
}

func (t *slotTx) ConfirmHold(ctx context.Context, hold domain.Hold) (domain.Reservation, error) {
	if err := t.setHoldStatus(ctx, hold.ID, domain.HoldConfirmed); err != nil {
		return domain.Reservation{}, err
	}
	reservation, err := scanReservation(t.tx.QueryRow(ctx, `
		INSERT INTO reservations (hold_id, slot_id, client_id, quantity, created_at)
		VALUES ($1, $2, $3, $4, $5) RETURNING `+reservationColumns,
		hold.ID.String(), t.slot.ID.String(), hold.ClientID, hold.Quantity, t.now))
	if err != nil {
		return domain.Reservation{}, fmt.Errorf("insert reservation: %w", err)
	}
	return reservation, t.addUnits(ctx, -hold.Quantity, hold.Quantity)
}

func (t *slotTx) Reservation(ctx context.Context, id uuid.UUID) (domain.Reservation, error) {
	return readReservation(t.tx.QueryRow(ctx,
		`SELECT `+reservationColumns+` FROM reservations WHERE id = $1 AND slot_id = $2`,
		id.String(), t.slot.ID.String()))
}

func (t *slotTx) ReservationByHold(ctx context.Context, holdID uuid.UUID) (domain.Reservation, error) {
	return readReservation(t.tx.QueryRow(ctx,
		`SELECT `+reservationColumns+` FROM reservations WHERE hold_id = $1`, holdID.String()))
}

func (t *slotTx) CancelReservation(ctx context.Context, r domain.Reservation) error {
	tag, err := t.tx.Exec(ctx, `
		UPDATE reservations SET status = 'cancelled', cancelled_at = $2
		WHERE id = $1 AND status = 'confirmed'`, r.ID.String(), t.now)
	if err != nil {
		return fmt.Errorf("cancel reservation: %w", err)
	}
	if tag.RowsAffected() != 1 {
		return errors.New("cancel reservation: it is not confirmed")
	}
	return t.addUnits(ctx, 0, -r.Quantity)
}
