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

package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// MaxLastErrorLength bounds the last_error column. Fetch errors can contain
// long URL or resolver messages, so they are truncated before storage.
const MaxLastErrorLength = 500

// DueNest is the minimal listing snapshot needed to run a health check.
type DueNest struct {
	NestID              string
	URL                 string
	PublicKey           string
	Status              string
	ConsecutiveFailures int
}

// HealthResult is the outcome recorded for one health check.
type HealthResult struct {
	Status              string
	ConsecutiveFailures int
}

// ClaimDueNests leases up to limit due, non-delisted listings and returns the
// identity needed to verify them. The claim moves next_check_at forward by
// lease, so a crashed worker's records become due again after the lease.
// Concurrent claimers use SKIP LOCKED and never receive the same listing.
func (s *Store) ClaimDueNests(ctx context.Context, now time.Time, limit int, lease time.Duration) ([]DueNest, error) {
	if limit <= 0 {
		return nil, nil
	}
	if lease <= 0 {
		return nil, errors.New("claim lease must be positive")
	}

	rows, err := s.pool.Query(ctx, `
		WITH due AS (
			SELECT nest_id
			FROM nests
			WHERE status <> 'delisted' AND next_check_at <= $1
			ORDER BY next_check_at, nest_id
			LIMIT $2
			FOR UPDATE SKIP LOCKED
		)
		UPDATE nests AS n
		SET next_check_at = $3
		FROM due
		WHERE n.nest_id = due.nest_id
		RETURNING n.nest_id, n.url, n.public_key, n.status, n.consecutive_failures
	`, now, limit, now.Add(lease))
	if err != nil {
		return nil, fmt.Errorf("claim due nests: %w", err)
	}
	defer rows.Close()

	var due []DueNest
	for rows.Next() {
		var nest DueNest
		if err := rows.Scan(&nest.NestID, &nest.URL, &nest.PublicKey, &nest.Status, &nest.ConsecutiveFailures); err != nil {
			return nil, fmt.Errorf("scan due nest: %w", err)
		}
		due = append(due, nest)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate due nests: %w", err)
	}
	return due, nil
}

// RecordHealthSuccess records a successful well-known verification. It refreshes
// the observation timestamps, clears the failure state, restores listed status,
// and schedules the next base-interval check. A delisted record is preserved.
func (s *Store) RecordHealthSuccess(ctx context.Context, nestID string, now, nextCheckAt time.Time) (string, error) {
	var status string
	err := s.pool.QueryRow(ctx, `
		UPDATE nests SET
			status = CASE WHEN status = 'delisted' THEN status ELSE 'listed' END,
			verified_at = $2,
			last_seen_at = $2,
			consecutive_failures = 0,
			last_error = NULL,
			next_check_at = $3,
			updated_at = $2
		WHERE nest_id = $1
		RETURNING status
	`, nestID, now, nextCheckAt).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("record health success: %w", err)
	}
	return status, nil
}

// RecordHealthFailure records a failed well-known verification. It increments the
// failure counter, stores a bounded error, moves a non-delisted listing to
// unreachable at threshold, and schedules the next backoff check. A delisted
// record is preserved even when an admin delists it during a check.
func (s *Store) RecordHealthFailure(ctx context.Context, nestID string, now time.Time, threshold int, lastError string, nextCheckAt time.Time) (*HealthResult, error) {
	if threshold < 1 {
		return nil, errors.New("failure threshold must be at least 1")
	}

	var result HealthResult
	err := s.pool.QueryRow(ctx, `
		UPDATE nests SET
			consecutive_failures = consecutive_failures + 1,
			last_error = left($2, $3),
			status = CASE
				WHEN status = 'delisted' THEN status
				WHEN consecutive_failures + 1 >= $4 THEN 'unreachable'
				ELSE status
			END,
			next_check_at = $5,
			updated_at = $1
		WHERE nest_id = $6
		RETURNING status, consecutive_failures
	`, now, lastError, MaxLastErrorLength, threshold, nextCheckAt, nestID).Scan(
		&result.Status,
		&result.ConsecutiveFailures,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("record health failure: %w", err)
	}
	return &result, nil
}

// TriggerNestCheck makes a listed or unreachable record due immediately. It
// returns ErrNotFound for unknown and delisted records so callers cannot use
// the trigger to reveal or resurrect a hidden listing.
func (s *Store) TriggerNestCheck(ctx context.Context, nestID string, now time.Time) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE nests SET next_check_at = $2
		WHERE nest_id = $1 AND status <> 'delisted'
	`, nestID, now)
	if err != nil {
		return fmt.Errorf("trigger nest check: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}
