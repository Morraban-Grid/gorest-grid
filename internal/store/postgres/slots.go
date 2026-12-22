package postgres

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Morraban-Grid/gorest-grid/internal/domain"
	"github.com/Morraban-Grid/gorest-grid/internal/service"
)

var _ service.SlotStore = (*Store)(nil)

// selectSlots reads slots with effective values: holds that are overdue but not
// yet swept are not counted (BR-03). $1 overrides the database clock in tests;
// the time is read once per statement (ADR-004).
const selectSlots = `
WITH clock AS MATERIALIZED (SELECT coalesce($1::timestamptz, clock_timestamp()) AS now)
SELECT s.id, s.name, s.capacity,
       s.held - (SELECT coalesce(sum(h.quantity), 0)::int FROM holds h, clock
                 WHERE h.slot_id = s.id AND h.status = 'active' AND h.expires_at <= clock.now),
       s.confirmed, s.max_per_client, s.status, s.starts_at, s.created_at
FROM slots s`

// CreateSlot inserts an open, empty slot.
func (s *Store) CreateSlot(ctx context.Context, n domain.NewSlot) (domain.Slot, error) {
	ctx, cancel := s.bounded(ctx)
	defer cancel()
	row := s.pool.QueryRow(ctx, `
		WITH clock AS MATERIALIZED (SELECT coalesce($5::timestamptz, clock_timestamp()) AS now)
		INSERT INTO slots (name, capacity, max_per_client, starts_at, created_at, updated_at)
		SELECT $1, $2, $3, $4, now, now FROM clock
		RETURNING id, name, capacity, held, confirmed, max_per_client, status, starts_at, created_at`,
		n.Name, n.Capacity, n.PerClientLimit(), n.StartsAt, s.fixedTime())
	slot, err := scanSlot(row)
	if err != nil {
		return domain.Slot{}, translate(fmt.Errorf("insert slot: %w", err))
	}
	return slot, nil
}

// GetSlot returns one slot.
func (s *Store) GetSlot(ctx context.Context, id uuid.UUID) (domain.Slot, error) {
	ctx, cancel := s.bounded(ctx)
	defer cancel()
	slot, err := scanSlot(s.pool.QueryRow(ctx, selectSlots+` WHERE s.id = $2`, s.fixedTime(), id.String()))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Slot{}, domain.NotFound("slot not found")
	}
	if err != nil {
		return domain.Slot{}, translate(fmt.Errorf("read slot: %w", err))
	}
	return slot, nil
}

// ListSlots returns up to query.Limit slots after the cursor, oldest first.
func (s *Store) ListSlots(ctx context.Context, query service.SlotQuery) ([]domain.Slot, error) {
	ctx, cancel := s.bounded(ctx)
	defer cancel()
	var after, status *string
	if query.After != nil {
		value := query.After.String()
		after = &value
	}
	if query.Status != nil {
		value := string(*query.Status)
		status = &value
	}
	rows, err := s.pool.Query(ctx, selectSlots+`
		WHERE ($2::uuid IS NULL OR s.id > $2) AND ($3::text IS NULL OR s.status = $3)
		ORDER BY s.id LIMIT $4`,
		s.fixedTime(), after, status, query.Limit)
	if err != nil {
		return nil, translate(fmt.Errorf("list slots: %w", err))
	}
	slots, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.Slot, error) {
		return scanSlot(row)
	})
	if err != nil {
		return nil, translate(fmt.Errorf("list slots: %w", err))
	}
	return slots, nil
}

func scanSlot(row pgx.Row) (domain.Slot, error) {
	var (
		slot   domain.Slot
		id     string
		status string
		starts *time.Time
	)
	err := row.Scan(&id, &slot.Name, &slot.Capacity, &slot.Held, &slot.Confirmed,
		&slot.MaxPerClient, &status, &starts, &slot.CreatedAt)
	if err != nil {
		return domain.Slot{}, err
	}
	if slot.ID, err = uuid.Parse(id); err != nil {
		return domain.Slot{}, fmt.Errorf("parse slot id: %w", err)
	}
	slot.Status = domain.SlotStatus(status)
	slot.CreatedAt = slot.CreatedAt.UTC()
	if starts != nil {
		utc := starts.UTC()
		slot.StartsAt = &utc
	}
	return slot, nil
}

// translate turns an unreachable or overloaded database into
// domain.CodeUnavailable. Business errors pass through.
func translate(err error) error {
	var (
		known   *domain.Error
		connect *pgconn.ConnectError
		server  *pgconn.PgError
	)
	if errors.As(err, &known) {
		return err
	}
	busy := errors.As(err, &connect) || pgconn.Timeout(err) || errors.Is(err, context.DeadlineExceeded)
	if errors.As(err, &server) {
		// lock_not_available, query_canceled, admin_shutdown, too_many_connections
		busy = busy || slices.Contains([]string{"55P03", "57014", "57P01", "53300"}, server.Code)
	}
	if busy {
		return errors.Join(&domain.Error{Code: domain.CodeUnavailable, Detail: "database busy or unavailable"}, err)
	}
	return err
}
