package postgres

import (
	"context"
	"crypto/subtle"
	"encoding/json/v2"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/Morraban-Grid/gorest-grid/internal/domain"
	"github.com/Morraban-Grid/gorest-grid/internal/service"
)

const (
	holdColumns        = `id, slot_id, client_id, quantity, status, expires_at, created_at`
	reservationColumns = `id, hold_id, slot_id, client_id, quantity, status, created_at, cancelled_at`
	createdStatus      = 201
)

// storedHold is the remembered result of a request. Its field names are part of
// the stored data and must stay compatible while keys are retained.
type storedHold struct {
	ID        string    `json:"id"`
	SlotID    string    `json:"slot_id"`
	ClientID  string    `json:"client_id"`
	Quantity  int       `json:"quantity"`
	Status    string    `json:"status"`
	ExpiresAt time.Time `json:"expires_at"`
	CreatedAt time.Time `json:"created_at"`
}

// CreateHoldOnce claims the key before locking the slot. A concurrent request
// with the same key waits on the insert until the first one finishes.
func (s *Store) CreateHoldOnce(ctx context.Context, slotID uuid.UUID, claim service.Claim,
	fn func(service.SlotTx) (domain.Hold, error)) (hold domain.Hold, replayed bool, err error) {
	var expired int
	err = s.inTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `
			INSERT INTO idempotency_keys (client_id, key, request_hash, created_at)
			VALUES ($1, $2, $3, coalesce($4::timestamptz, clock_timestamp()))
			ON CONFLICT DO NOTHING`, claim.ClientID, claim.Key, claim.Hash, s.fixedTime())
		if err != nil {
			return fmt.Errorf("claim key: %w", err)
		}
		if tag.RowsAffected() == 0 {
			replayed = true
			hold, err = replay(ctx, tx, claim)
			return err
		}

		locked, err := s.lock(ctx, tx, slotID)
		if err != nil {
			return err
		}
		expired = locked.expired
		if hold, err = fn(locked); err != nil {
			return err // the rollback also frees the key
		}
		body, err := json.Marshal(storedHold{
			ID: hold.ID.String(), SlotID: hold.SlotID.String(), ClientID: hold.ClientID,
			Quantity: hold.Quantity, Status: string(hold.Status),
			ExpiresAt: hold.ExpiresAt, CreatedAt: hold.CreatedAt,
		})
		if err != nil {
			return fmt.Errorf("encode response: %w", err)
		}
		_, err = tx.Exec(ctx, `
			UPDATE idempotency_keys SET status_code = $3, response = $4 WHERE client_id = $1 AND key = $2`,
			claim.ClientID, claim.Key, createdStatus, body)
		if err != nil {
			return fmt.Errorf("remember response: %w", err)
		}
		return nil
	})
	if err != nil {
		return domain.Hold{}, false, err
	}
	s.expiryObserver(expired)
	return hold, replayed, nil
}

func replay(ctx context.Context, tx pgx.Tx, claim service.Claim) (domain.Hold, error) {
	var hash, body []byte
	err := tx.QueryRow(ctx,
		`SELECT request_hash, response FROM idempotency_keys WHERE client_id = $1 AND key = $2`,
		claim.ClientID, claim.Key).Scan(&hash, &body)
	if err != nil {
		return domain.Hold{}, fmt.Errorf("read key: %w", err)
	}
	if subtle.ConstantTimeCompare(hash, claim.Hash) != 1 {
		return domain.Hold{}, &domain.Error{Code: domain.CodeKeyReused,
			Detail: "this Idempotency-Key was used for a different request"}
	}
	var stored storedHold
	if err := json.Unmarshal(body, &stored); err != nil {
		return domain.Hold{}, fmt.Errorf("decode response: %w", err)
	}
	hold := domain.Hold{ClientID: stored.ClientID, Quantity: stored.Quantity,
		Status: domain.HoldStatus(stored.Status), ExpiresAt: stored.ExpiresAt, CreatedAt: stored.CreatedAt}
	if hold.ID, err = uuid.Parse(stored.ID); err != nil {
		return domain.Hold{}, fmt.Errorf("decode response: %w", err)
	}
	if hold.SlotID, err = uuid.Parse(stored.SlotID); err != nil {
		return domain.Hold{}, fmt.Errorf("decode response: %w", err)
	}
	return hold, nil
}

// FindHold reads a hold without locking.
func (s *Store) FindHold(ctx context.Context, id uuid.UUID) (domain.Hold, time.Time, error) {
	ctx, cancel := s.bounded(ctx)
	defer cancel()
	var now time.Time
	row := s.pool.QueryRow(ctx,
		`SELECT `+holdColumns+`, coalesce($2::timestamptz, clock_timestamp()) FROM holds WHERE id = $1`,
		id.String(), s.fixedTime())
	hold, err := readHold(row, &now)
	if err != nil {
		return domain.Hold{}, time.Time{}, translate(err)
	}
	return hold, now, nil
}

// FindReservation reads a reservation without locking.
func (s *Store) FindReservation(ctx context.Context, id uuid.UUID) (domain.Reservation, error) {
	ctx, cancel := s.bounded(ctx)
	defer cancel()
	reservation, err := readReservation(s.pool.QueryRow(ctx,
		`SELECT `+reservationColumns+` FROM reservations WHERE id = $1`, id.String()))
	if err != nil {
		return domain.Reservation{}, translate(err)
	}
	return reservation, nil
}

// ExpireOverdue cleans up slots nobody is writing to. Slots locked by a request
// or another sweeper are skipped.
func (s *Store) ExpireOverdue(ctx context.Context, maxSlots int) (int, error) {
	queryCtx, cancel := s.bounded(ctx)
	defer cancel()
	rows, err := s.pool.Query(queryCtx, `
		SELECT DISTINCT slot_id::text FROM holds
		WHERE status = 'active' AND expires_at <= coalesce($1::timestamptz, clock_timestamp())
		LIMIT $2`, s.fixedTime(), maxSlots)
	if err != nil {
		return 0, translate(fmt.Errorf("find overdue holds: %w", err))
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return 0, translate(fmt.Errorf("find overdue holds: %w", err))
	}

	total := 0
	for _, id := range ids {
		var count int
		err := s.inTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
			slot := &slotTx{tx: tx}
			err := tx.QueryRow(ctx, `
				SELECT id::text, coalesce($2::timestamptz, clock_timestamp())
				FROM slots WHERE id = $1 FOR UPDATE SKIP LOCKED`, id, s.fixedTime()).Scan(new(string), &slot.now)
			if errors.Is(err, pgx.ErrNoRows) {
				return nil
			}
			if err != nil {
				return fmt.Errorf("lock slot: %w", err)
			}
			if slot.slot.ID, err = uuid.Parse(id); err != nil {
				return err
			}
			count, err = slot.expireOverdue(ctx)
			return err
		})
		if err != nil {
			return total, err
		}
		s.expiryObserver(count)
		total += count
	}
	return total, nil
}

// PurgeClaims forgets idempotency keys older than the retention period.
func (s *Store) PurgeClaims(ctx context.Context, olderThan time.Duration) (int, error) {
	ctx, cancel := s.bounded(ctx)
	defer cancel()
	tag, err := s.pool.Exec(ctx, `
		DELETE FROM idempotency_keys
		WHERE created_at < coalesce($1::timestamptz, clock_timestamp()) - make_interval(secs => $2)`,
		s.fixedTime(), olderThan.Seconds())
	if err != nil {
		return 0, translate(fmt.Errorf("purge keys: %w", err))
	}
	return int(tag.RowsAffected()), nil
}

// scanHold reads holdColumns, followed by any extra columns.
func scanHold(row pgx.Row, extra ...any) (domain.Hold, error) {
	var (
		hold               domain.Hold
		id, slotID, status string
	)
	targets := append([]any{&id, &slotID, &hold.ClientID, &hold.Quantity, &status,
		&hold.ExpiresAt, &hold.CreatedAt}, extra...)
	if err := row.Scan(targets...); err != nil {
		return domain.Hold{}, err
	}
	var err error
	if hold.ID, err = uuid.Parse(id); err != nil {
		return domain.Hold{}, fmt.Errorf("parse hold id: %w", err)
	}
	if hold.SlotID, err = uuid.Parse(slotID); err != nil {
		return domain.Hold{}, fmt.Errorf("parse slot id: %w", err)
	}
	hold.Status = domain.HoldStatus(status)
	hold.ExpiresAt, hold.CreatedAt = hold.ExpiresAt.UTC(), hold.CreatedAt.UTC()
	return hold, nil
}

func readHold(row pgx.Row, extra ...any) (domain.Hold, error) {
	hold, err := scanHold(row, extra...)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Hold{}, domain.NotFound("hold not found")
	}
	if err != nil {
		return domain.Hold{}, fmt.Errorf("read hold: %w", err)
	}
	return hold, nil
}

func scanReservation(row pgx.Row) (domain.Reservation, error) {
	var (
		r                          domain.Reservation
		id, holdID, slotID, status string
	)
	if err := row.Scan(&id, &holdID, &slotID, &r.ClientID, &r.Quantity, &status,
		&r.CreatedAt, &r.CancelledAt); err != nil {
		return domain.Reservation{}, err
	}
	var err error
	for _, field := range []struct {
		text string
		into *uuid.UUID
	}{{id, &r.ID}, {holdID, &r.HoldID}, {slotID, &r.SlotID}} {
		if *field.into, err = uuid.Parse(field.text); err != nil {
			return domain.Reservation{}, fmt.Errorf("parse id: %w", err)
		}
	}
	r.Status = domain.ReservationStatus(status)
	r.CreatedAt = r.CreatedAt.UTC()
	if r.CancelledAt != nil {
		utc := r.CancelledAt.UTC()
		r.CancelledAt = &utc
	}
	return r, nil
}

func readReservation(row pgx.Row) (domain.Reservation, error) {
	r, err := scanReservation(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Reservation{}, domain.NotFound("reservation not found")
	}
	if err != nil {
		return domain.Reservation{}, fmt.Errorf("read reservation: %w", err)
	}
	return r, nil
}
