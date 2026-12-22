// Package postgres stores the service data in PostgreSQL.
package postgres

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Morraban-Grid/gorest-grid/internal/metrics"
)

// Store gives access to the database.
type Store struct {
	pool          *pgxpool.Pool
	schemaVersion int64
	now           func() time.Time // nil means the database clock

	lockTimeout      time.Duration
	statementTimeout time.Duration
	expiryObserver   func(int)
}

// NFR-07: default bounds of database waits.
const (
	defaultLockTimeout      = 2 * time.Second
	defaultStatementTimeout = 5 * time.Second
)

// Option configures a Store.
type Option func(*Store)

// WithClock replaces the database clock. Only tests use it (ADR-004).
func WithClock(now func() time.Time) Option {
	return func(s *Store) { s.now = now }
}

// WithTimeouts changes how long to wait for a lock and for an operation.
func WithTimeouts(lock, statement time.Duration) Option {
	return func(s *Store) { s.lockTimeout, s.statementTimeout = lock, statement }
}

// WithExpiryObserver is called with the number of holds each committed
// transaction marked expired.
func WithExpiryObserver(observe func(int)) Option {
	return func(s *Store) { s.expiryObserver = observe }
}

// PoolStats reports the connection pool.
func (s *Store) PoolStats() metrics.PoolStats {
	stat := s.pool.Stat()
	return metrics.PoolStats{Idle: int(stat.IdleConns()), Acquired: int(stat.AcquiredConns()),
		Constructing: int(stat.ConstructingConns()), Max: int(stat.MaxConns())}
}

// Open creates a connection pool. It does not require the database to be
// reachable yet; use Ready to check that.
func Open(ctx context.Context, url string, options ...Option) (*Store, error) {
	version, err := latestVersion()
	if err != nil {
		return nil, err
	}
	config, err := pgxpool.ParseConfig(url)
	if err != nil {
		// The parser error can quote the URL, which may contain a password.
		return nil, errors.New("invalid database URL")
	}
	store := &Store{schemaVersion: version,
		lockTimeout: defaultLockTimeout, statementTimeout: defaultStatementTimeout,
		expiryObserver: func(int) {}}
	for _, option := range options {
		option(store)
	}
	config.ConnConfig.RuntimeParams["lock_timeout"] = strconv.FormatInt(store.lockTimeout.Milliseconds(), 10)
	config.ConnConfig.RuntimeParams["statement_timeout"] = strconv.FormatInt(store.statementTimeout.Milliseconds(), 10)
	// Frees the slot lock if an instance disappears in the middle of a transaction.
	config.ConnConfig.RuntimeParams["idle_in_transaction_session_timeout"] =
		strconv.FormatInt(store.statementTimeout.Milliseconds(), 10)
	if store.pool, err = pgxpool.NewWithConfig(ctx, config); err != nil {
		return nil, fmt.Errorf("create pool: %w", err)
	}
	return store, nil
}

// fixedTime returns the injected time, or nil to let the database decide.
func (s *Store) fixedTime() *time.Time {
	if s.now == nil {
		return nil
	}
	t := s.now()
	return &t
}

// Close releases the connections.
func (s *Store) Close() { s.pool.Close() }

// Ready reports whether the database is reachable and its schema is at least
// the version this binary was built with. A newer schema is accepted so that
// old instances stay ready during a rolling deployment.
func (s *Store) Ready(ctx context.Context) error {
	var version int64
	err := s.pool.QueryRow(ctx,
		`SELECT coalesce(max(version_id), 0) FROM goose_db_version WHERE is_applied`).Scan(&version)
	if err != nil {
		return fmt.Errorf("read schema version: %w", err)
	}
	if version < s.schemaVersion {
		return fmt.Errorf("schema version %d is older than %d", version, s.schemaVersion)
	}
	return nil
}
