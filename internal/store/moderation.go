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
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// AdminNestQuery is a parsed admin listing query. Status is empty for every
// status, including delisted.
type AdminNestQuery struct {
	Status string
	Limit  int
	After  *AdminNestKey
}

// AdminNestKey is the last listing of a previous admin page.
type AdminNestKey struct {
	CreatedAt time.Time
	NestID    string
}

// ListAdminNests returns records for moderation, including delisted records,
// ordered newest first with nest_id as the tie-breaker. It returns at most
// Limit+1 rows so callers can detect a further page.
func (s *Store) ListAdminNests(ctx context.Context, query AdminNestQuery) ([]Nest, error) {
	if query.Limit <= 0 {
		return nil, errors.New("admin nest limit must be positive")
	}

	args := make([]any, 0, 4)
	addArg := func(value any) string {
		args = append(args, value)
		return fmt.Sprintf("$%d", len(args))
	}

	var clauses []string
	if query.Status != "" {
		clauses = append(clauses, "status = "+addArg(query.Status))
	}
	if query.After != nil {
		created := addArg(query.After.CreatedAt)
		nestID := addArg(query.After.NestID)
		clauses = append(clauses, fmt.Sprintf(
			"(created_at < %s OR (created_at = %s AND nest_id > %s))",
			created, created, nestID,
		))
	}

	statement := selectNest
	if len(clauses) > 0 {
		statement += ` WHERE ` + strings.Join(clauses, " AND ")
	}
	statement += ` ORDER BY created_at DESC, nest_id ASC LIMIT ` + addArg(query.Limit+1)

	rows, err := s.pool.Query(ctx, statement, args...)
	if err != nil {
		return nil, fmt.Errorf("list admin nests: %w", err)
	}
	defer rows.Close()

	nests := make([]Nest, 0, query.Limit+1)
	for rows.Next() {
		nest, err := scanNest(rows)
		if err != nil {
			return nil, fmt.Errorf("scan admin nest: %w", err)
		}
		nests = append(nests, *nest)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate admin nests: %w", err)
	}

	pointers := make([]*Nest, len(nests))
	for i := range nests {
		pointers[i] = &nests[i]
	}
	if err := s.loadTagsForNests(ctx, pointers); err != nil {
		return nil, err
	}
	return nests, nil
}

// NestModeration changes a listing's moderation state. The status change and
// the audit entry commit atomically. Relisting clears the failure state and
// makes the record due for a health check immediately. A relist that would
// conflict with another active listing on the same URL returns ErrConflict.
type NestModeration struct {
	NestID string
	Listed bool
	Now    time.Time
	Audit  AdminAudit
}

// ModerateNest applies a delist or relist with its audit entry.
func (s *Store) ModerateNest(ctx context.Context, moderation NestModeration) (*Nest, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin nest moderation: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	var nest *Nest
	if moderation.Listed {
		nest, err = scanNest(tx.QueryRow(ctx, `
			UPDATE nests SET
				status = 'listed',
				consecutive_failures = 0,
				last_error = NULL,
				next_check_at = $2,
				updated_at = $2
			WHERE nest_id = $1
			RETURNING `+nestColumns, moderation.NestID, moderation.Now))
	} else {
		nest, err = scanNest(tx.QueryRow(ctx, `
			UPDATE nests SET status = 'delisted', updated_at = $2
			WHERE nest_id = $1
			RETURNING `+nestColumns, moderation.NestID, moderation.Now))
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		if isUniqueViolation(err) {
			return nil, ErrConflict
		}
		return nil, fmt.Errorf("moderate nest: %w", err)
	}

	if err := insertAdminAudit(ctx, tx, moderation.Audit); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit nest moderation: %w", err)
	}
	if err := s.loadTags(ctx, nest); err != nil {
		return nil, err
	}
	return nest, nil
}
