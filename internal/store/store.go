// Huginn Flock — a replaceable public discovery service for self-hosted Huginn nests.
// Copyright (C) 2026 Artemii Fedotov (n45037)
//
// This program is free software: you can redistribute it and/or modify
// it under the terms of the GNU Affero General Public License as published
// by the Free Software Foundation, either version 3 of the License, or
// (at your option) any later version.
//
// This program is distributed in the hope that it will be useful,
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
// GNU Affero General Public License for more details.
//
// You should have received a copy of the GNU Affero General Public License
// along with this program.  If not, see <https://www.gnu.org/licenses/>.

// Package store owns the PostgreSQL pool, schema migrations, and queries.
package store

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Store is the PostgreSQL-backed data layer. Handlers depend on narrow
// interfaces implemented by this type rather than on pgx directly.
type Store struct {
	pool *pgxpool.Pool
}

// Open builds a pgx pool and waits until PostgreSQL accepts a ping or the
// connect timeout expires. The database URL is never logged.
func Open(ctx context.Context, databaseURL string, maxConns int, connectTimeout time.Duration, logger *slog.Logger) (*Store, error) {
	poolConfig, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, fmt.Errorf("parse database url: %w", err)
	}
	if maxConns > 0 {
		if maxConns > math.MaxInt32 {
			return nil, fmt.Errorf("max connections %d exceeds supported limit", maxConns)
		}
		poolConfig.MaxConns = int32(maxConns) //nolint:gosec // bounded above.
	}

	pool, err := pgxpool.NewWithConfig(ctx, poolConfig)
	if err != nil {
		return nil, fmt.Errorf("create postgres pool: %w", err)
	}

	if err := waitForPostgres(ctx, pool, connectTimeout, logger); err != nil {
		pool.Close()
		return nil, err
	}

	return &Store{pool: pool}, nil
}

func waitForPostgres(ctx context.Context, pool *pgxpool.Pool, connectTimeout time.Duration, logger *slog.Logger) error {
	ctx, cancel := context.WithTimeout(ctx, connectTimeout)
	defer cancel()

	backoff := 250 * time.Millisecond
	const maxBackoff = 4 * time.Second

	for attempt := 1; ; attempt++ {
		pingCtx, pingCancel := context.WithTimeout(ctx, 3*time.Second)
		err := pool.Ping(pingCtx)
		pingCancel()
		if err == nil {
			return nil
		}

		if ctx.Err() != nil {
			return fmt.Errorf("postgres not reachable within %s: %w", connectTimeout, err)
		}

		if logger != nil {
			logger.Warn("waiting for postgres",
				"attempt", attempt,
				"retry_in", backoff.String(),
				"error", err,
			)
		}

		timer := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			timer.Stop()
			return fmt.Errorf("postgres not reachable within %s: %w", connectTimeout, err)
		case <-timer.C:
		}

		backoff *= 2
		if backoff > maxBackoff {
			backoff = maxBackoff
		}
	}
}

// New wraps an existing pool. It is primarily useful in tests.
func New(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

// Ping verifies that the database is reachable.
func (s *Store) Ping(ctx context.Context) error {
	if s == nil || s.pool == nil {
		return fmt.Errorf("store is not initialized")
	}
	return s.pool.Ping(ctx)
}

// Pool exposes the underlying pool for migrations and future store methods.
func (s *Store) Pool() *pgxpool.Pool {
	if s == nil {
		return nil
	}
	return s.pool
}

// Close releases all pooled connections.
func (s *Store) Close() {
	if s == nil || s.pool == nil {
		return
	}
	s.pool.Close()
}
