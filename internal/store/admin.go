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

// Admin token capabilities understood by this flock. Full admin tokens may
// mutate; read-only tokens may only use the admin list endpoints.
const (
	CapabilityAdmin    = "admin"
	CapabilityReadOnly = "read_only"
)

// AdminToken is one active operator token. Hash is the SHA-256 digest of the
// bearer token; the plaintext never reaches the store.
type AdminToken struct {
	ID           string
	Hash         []byte
	Label        string
	Capabilities []string
	CreatedAt    time.Time
}

// AdminTokenSpec is one configured token to provision at startup.
type AdminTokenSpec struct {
	ID           string
	Hash         []byte
	Label        string
	Capabilities []string
}

// AdminAudit is one internal moderation audit entry.
type AdminAudit struct {
	ID        string
	Actor     string
	Action    string
	Target    string
	Metadata  []byte
	CreatedAt time.Time
}

// SyncAdminTokens makes the active token set match the configured specs. Tokens
// are matched by digest: an existing row keeps its ID and creation time, while
// configured tokens that disappeared are revoked. Passing no specs revokes
// every active token, which disables the admin API.
func (s *Store) SyncAdminTokens(ctx context.Context, specs []AdminTokenSpec, now time.Time) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin admin token sync: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	hashes := make([][]byte, 0, len(specs))
	for _, spec := range specs {
		if len(spec.Hash) != 32 {
			return errors.New("admin token hash must be 32 bytes")
		}
		if spec.ID == "" {
			return errors.New("admin token specification is missing an id")
		}
		hashes = append(hashes, spec.Hash)
		if _, err := tx.Exec(ctx, `
			INSERT INTO admin_tokens (id, token_hash, label, capabilities, created_at)
			VALUES ($1, $2, $3, $4, $5)
			ON CONFLICT (token_hash) DO UPDATE SET
				label = EXCLUDED.label,
				capabilities = EXCLUDED.capabilities,
				revoked_at = NULL
		`, spec.ID, spec.Hash, spec.Label, spec.Capabilities, now); err != nil {
			return fmt.Errorf("upsert admin token: %w", err)
		}
	}

	if len(hashes) == 0 {
		if _, err := tx.Exec(ctx, `
			UPDATE admin_tokens SET revoked_at = $1 WHERE revoked_at IS NULL
		`, now); err != nil {
			return fmt.Errorf("revoke admin tokens: %w", err)
		}
	} else if _, err := tx.Exec(ctx, `
		UPDATE admin_tokens SET revoked_at = $1
		WHERE revoked_at IS NULL AND token_hash <> ALL($2::bytea[])
	`, now, hashes); err != nil {
		return fmt.Errorf("revoke removed admin tokens: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit admin token sync: %w", err)
	}
	return nil
}

// ListActiveAdminTokens returns every non-revoked token. The table is small
// (operator tokens only), so authentication can compare all hashes.
func (s *Store) ListActiveAdminTokens(ctx context.Context) ([]AdminToken, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, token_hash, label, capabilities, created_at
		FROM admin_tokens
		WHERE revoked_at IS NULL
		ORDER BY created_at, id
	`)
	if err != nil {
		return nil, fmt.Errorf("list admin tokens: %w", err)
	}
	defer rows.Close()

	var tokens []AdminToken
	for rows.Next() {
		var token AdminToken
		if err := rows.Scan(&token.ID, &token.Hash, &token.Label, &token.Capabilities, &token.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan admin token: %w", err)
		}
		tokens = append(tokens, token)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate admin tokens: %w", err)
	}
	return tokens, nil
}

func insertAdminAudit(ctx context.Context, tx pgx.Tx, entry AdminAudit) error {
	metadata := entry.Metadata
	if len(metadata) == 0 {
		metadata = []byte("{}")
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO admin_audit (id, actor, action, target, metadata, created_at)
		VALUES ($1, $2, $3, $4, $5, $6)
	`, entry.ID, entry.Actor, entry.Action, entry.Target, metadata, entry.CreatedAt); err != nil {
		return fmt.Errorf("insert admin audit: %w", err)
	}
	return nil
}
