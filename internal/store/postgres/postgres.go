// Package postgres stores the service data in PostgreSQL.
package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Store gives access to the database.
type Store struct {
	pool          *pgxpool.Pool
	schemaVersion int64
}

// Open creates a connection pool. It does not require the database to be
// reachable yet; use Ready to check that.
func Open(ctx context.Context, url string) (*Store, error) {
	version, err := latestVersion()
	if err != nil {
		return nil, err
	}
	config, err := pgxpool.ParseConfig(url)
	if err != nil {
		// The parser error can quote the URL, which may contain a password.
		return nil, errors.New("invalid database URL")
	}
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		return nil, fmt.Errorf("create pool: %w", err)
	}
	return &Store{pool: pool, schemaVersion: version}, nil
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
