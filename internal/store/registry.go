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
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Store errors returned to callers that map them to protocol responses.
var (
	ErrNotFound = errors.New("not found")
	ErrConflict = errors.New("conflict")
)

// Nest status values from the protocol.
const (
	StatusListed      = "listed"
	StatusUnreachable = "unreachable"
	StatusDelisted    = "delisted"
)

// Registration actions from the protocol.
const (
	ActionRegister = "register"
	ActionUpdate   = "update"
	ActionDelete   = "delete"
)

// Software identifies the nest implementation.
type Software struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

// Limits is the public nest limit set.
type Limits struct {
	MessageLength int `json:"message_length"`
	AttachmentMB  int `json:"attachment_mb"`
}

// Nest is one public directory record.
type Nest struct {
	NestID              string
	URL                 string
	Name                string
	Description         *string
	IconURL             *string
	SpecVersion         string
	PublicKey           string
	APIVersions         []string
	APIBaseURL          string
	GatewayVersions     []string
	GatewayURL          string
	Features            map[string]bool
	Limits              *Limits
	Software            *Software
	Tags                []string
	Status              string
	VerifiedAt          time.Time
	LastSeenAt          time.Time
	CreatedAt           time.Time
	UpdatedAt           time.Time
	NextCheckAt         time.Time
	ConsecutiveFailures int
	LastError           *string
}

// Challenge is one stored registration challenge. The plaintext challenge is
// never stored or returned by the store.
type Challenge struct {
	ID        string
	NestID    string
	Action    string
	URL       string
	ExpiresAt time.Time
	UsedAt    *time.Time
}

// CreateChallenge stores a hashed, single-use challenge.
func (s *Store) CreateChallenge(ctx context.Context, id, nestID, action, url string, hash []byte, expiresAt time.Time) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO registration_challenges (id, nest_id, action, url, challenge_hash, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6)
	`, id, nestID, action, url, hash, expiresAt)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return ErrConflict
		}
		return fmt.Errorf("create challenge: %w", err)
	}
	return nil
}

// LookupChallenge returns the challenge for a hash, including used ones. The
// caller decides whether it is still usable.
func (s *Store) LookupChallenge(ctx context.Context, hash []byte) (*Challenge, error) {
	var challenge Challenge
	var usedAt *time.Time
	err := s.pool.QueryRow(ctx, `
		SELECT id, nest_id, action, url, expires_at, used_at
		FROM registration_challenges
		WHERE challenge_hash = $1
	`, hash).Scan(
		&challenge.ID,
		&challenge.NestID,
		&challenge.Action,
		&challenge.URL,
		&challenge.ExpiresAt,
		&usedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("lookup challenge: %w", err)
	}
	challenge.UsedAt = usedAt
	return &challenge, nil
}

// ConsumeChallenge marks a live challenge as used. It reports false when the
// challenge is already used, expired, or unknown.
func (s *Store) ConsumeChallenge(ctx context.Context, id string, now time.Time) (bool, error) {
	tag, err := s.pool.Exec(ctx, `
		UPDATE registration_challenges
		SET used_at = $2
		WHERE id = $1 AND used_at IS NULL AND expires_at > $2
	`, id, now)
	if err != nil {
		return false, fmt.Errorf("consume challenge: %w", err)
	}
	return tag.RowsAffected() == 1, nil
}

// CountActiveChallenges counts unused, unexpired challenges for a nest.
func (s *Store) CountActiveChallenges(ctx context.Context, nestID string, now time.Time) (int, error) {
	var count int
	if err := s.pool.QueryRow(ctx, `
		SELECT count(*) FROM registration_challenges
		WHERE nest_id = $1 AND used_at IS NULL AND expires_at > $2
	`, nestID, now).Scan(&count); err != nil {
		return 0, fmt.Errorf("count challenges: %w", err)
	}
	return count, nil
}

// GetNest returns one record in any status.
func (s *Store) GetNest(ctx context.Context, nestID string) (*Nest, error) {
	nest, err := scanNest(s.pool.QueryRow(ctx, selectNest+` WHERE nest_id = $1`, nestID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get nest: %w", err)
	}
	if err := s.loadTags(ctx, nest); err != nil {
		return nil, err
	}
	return nest, nil
}

// CreateNest inserts a listing and its tags in one transaction. A duplicate
// nest ID or an active duplicate URL returns ErrConflict.
func (s *Store) CreateNest(ctx context.Context, nest *Nest) error {
	features, limits, software, err := nestJSON(nest)
	if err != nil {
		return err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin create nest: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	_, err = tx.Exec(ctx, `
		INSERT INTO nests (
			nest_id, url, name, description, icon_url, spec_version, public_key,
			api_versions, api_base_url, gateway_versions, gateway_url,
			features, limits, software, status, verified_at, last_seen_at,
			created_at, updated_at, consecutive_failures, last_error
		) VALUES (
			$1, $2, $3, $4, $5, $6, $7,
			$8, $9, $10, $11,
			$12, $13, $14, $15, $16, $17,
			$18, $19, $20, $21
		)
	`,
		nest.NestID, nest.URL, nest.Name, nest.Description, nest.IconURL, nest.SpecVersion, nest.PublicKey,
		nest.APIVersions, nest.APIBaseURL, nest.GatewayVersions, nest.GatewayURL,
		features, limits, software, nest.Status, nest.VerifiedAt, nest.LastSeenAt,
		nest.CreatedAt, nest.UpdatedAt, nest.ConsecutiveFailures, nest.LastError,
	)
	if err != nil {
		if isUniqueViolation(err) {
			return ErrConflict
		}
		return fmt.Errorf("insert nest: %w", err)
	}
	if err := replaceTags(ctx, tx, nest.NestID, nest.Tags); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit create nest: %w", err)
	}
	return nil
}

// UpdateNest replaces the listing snapshot and tags. Unknown or delisted
// records return ErrNotFound; an active URL conflict returns ErrConflict.
func (s *Store) UpdateNest(ctx context.Context, nest *Nest) error {
	features, limits, software, err := nestJSON(nest)
	if err != nil {
		return err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin update nest: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	tag, err := tx.Exec(ctx, `
		UPDATE nests SET
			url = $2, name = $3, description = $4, icon_url = $5,
			spec_version = $6, public_key = $7,
			api_versions = $8, api_base_url = $9,
			gateway_versions = $10, gateway_url = $11,
			features = $12, limits = $13, software = $14,
			status = $15, verified_at = $16, last_seen_at = $17,
			updated_at = $18, consecutive_failures = $19, last_error = $20
		WHERE nest_id = $1 AND status <> 'delisted'
	`,
		nest.NestID, nest.URL, nest.Name, nest.Description, nest.IconURL,
		nest.SpecVersion, nest.PublicKey,
		nest.APIVersions, nest.APIBaseURL,
		nest.GatewayVersions, nest.GatewayURL,
		features, limits, software,
		nest.Status, nest.VerifiedAt, nest.LastSeenAt,
		nest.UpdatedAt, nest.ConsecutiveFailures, nest.LastError,
	)
	if err != nil {
		if isUniqueViolation(err) {
			return ErrConflict
		}
		return fmt.Errorf("update nest: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	if err := replaceTags(ctx, tx, nest.NestID, nest.Tags); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit update nest: %w", err)
	}
	return nil
}

// DeleteNest removes a listing and its tags. A missing record is not an error;
// a delisted record returns ErrConflict so moderation cannot be bypassed.
func (s *Store) DeleteNest(ctx context.Context, nestID string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin delete nest: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	var status string
	err = tx.QueryRow(ctx, `SELECT status FROM nests WHERE nest_id = $1 FOR UPDATE`, nestID).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("lock nest: %w", err)
	}
	if status == StatusDelisted {
		return ErrConflict
	}
	if _, err := tx.Exec(ctx, `DELETE FROM nests WHERE nest_id = $1`, nestID); err != nil {
		return fmt.Errorf("delete nest: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit delete nest: %w", err)
	}
	return nil
}

const nestColumns = `
	nest_id, url, name, description, icon_url, spec_version, public_key,
	api_versions, api_base_url, gateway_versions, gateway_url,
	features, limits, software, status,
	COALESCE(verified_at, created_at), COALESCE(last_seen_at, created_at),
	created_at, updated_at, next_check_at, consecutive_failures, last_error`

const selectNest = `SELECT ` + nestColumns + ` FROM nests`

type rowScanner interface {
	Scan(dest ...any) error
}

func scanNest(row rowScanner) (*Nest, error) {
	return scanNestExtras(row)
}

// scanNestExtras scans the standard nesting columns and then any extra
// destination values the caller appended to the SELECT list.
func scanNestExtras(row rowScanner, extra ...any) (*Nest, error) {
	var nest Nest
	var features, limits, software []byte
	dest := []any{
		&nest.NestID,
		&nest.URL,
		&nest.Name,
		&nest.Description,
		&nest.IconURL,
		&nest.SpecVersion,
		&nest.PublicKey,
		&nest.APIVersions,
		&nest.APIBaseURL,
		&nest.GatewayVersions,
		&nest.GatewayURL,
		&features,
		&limits,
		&software,
		&nest.Status,
		&nest.VerifiedAt,
		&nest.LastSeenAt,
		&nest.CreatedAt,
		&nest.UpdatedAt,
		&nest.NextCheckAt,
		&nest.ConsecutiveFailures,
		&nest.LastError,
	}
	dest = append(dest, extra...)
	err := row.Scan(dest...)
	if err != nil {
		return nil, err
	}
	if features != nil {
		if err := json.Unmarshal(features, &nest.Features); err != nil {
			return nil, fmt.Errorf("decode features: %w", err)
		}
	}
	if nest.Features == nil {
		nest.Features = map[string]bool{}
	}
	if limits != nil {
		var value Limits
		if err := json.Unmarshal(limits, &value); err != nil {
			return nil, fmt.Errorf("decode limits: %w", err)
		}
		nest.Limits = &value
	}
	if software != nil {
		var value Software
		if err := json.Unmarshal(software, &value); err != nil {
			return nil, fmt.Errorf("decode software: %w", err)
		}
		nest.Software = &value
	}
	return &nest, nil
}

func (s *Store) loadTags(ctx context.Context, nest *Nest) error {
	rows, err := s.pool.Query(ctx, `
		SELECT tag FROM nest_tags WHERE nest_id = $1 ORDER BY tag
	`, nest.NestID)
	if err != nil {
		return fmt.Errorf("load tags: %w", err)
	}
	defer rows.Close()

	nest.Tags = nil
	for rows.Next() {
		var tag string
		if err := rows.Scan(&tag); err != nil {
			return fmt.Errorf("scan tag: %w", err)
		}
		nest.Tags = append(nest.Tags, tag)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate tags: %w", err)
	}
	return nil
}

func replaceTags(ctx context.Context, tx pgx.Tx, nestID string, tags []string) error {
	if _, err := tx.Exec(ctx, `DELETE FROM nest_tags WHERE nest_id = $1`, nestID); err != nil {
		return fmt.Errorf("clear tags: %w", err)
	}
	if len(tags) == 0 {
		return nil
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO nest_tags (nest_id, tag)
		SELECT $1, tag FROM unnest($2::text[]) AS t(tag)
	`, nestID, tags); err != nil {
		return fmt.Errorf("insert tags: %w", err)
	}
	return nil
}

func nestJSON(nest *Nest) (features, limits, software []byte, err error) {
	if nest.Features == nil {
		nest.Features = map[string]bool{}
	}
	features, err = encodeJSON(nest.Features)
	if err != nil {
		return features, limits, software, fmt.Errorf("encode features: %w", err)
	}
	if nest.Limits != nil {
		limits, err = encodeJSON(nest.Limits)
		if err != nil {
			return features, limits, software, fmt.Errorf("encode limits: %w", err)
		}
	}
	if nest.Software != nil {
		software, err = encodeJSON(nest.Software)
		if err != nil {
			return features, limits, software, fmt.Errorf("encode software: %w", err)
		}
	}
	return features, limits, software, nil
}

func encodeJSON(value any) ([]byte, error) {
	return json.Marshal(value)
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}
