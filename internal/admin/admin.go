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

// Package admin implements operator authentication, moderation, and abuse
// reports. It does not know about Fiber.
package admin

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/huginn/huginn-flock/internal/id"
	"github.com/huginn/huginn-flock/internal/store"
)

// Admin capabilities understood by this flock.
const (
	CapabilityAdmin    = store.CapabilityAdmin
	CapabilityReadOnly = store.CapabilityReadOnly
)

// Permission is the capability an admin endpoint requires.
type Permission string

// Admin endpoint permissions.
const (
	// PermissionRead allows the admin list endpoints.
	PermissionRead Permission = "read"
	// PermissionAdmin allows every admin endpoint.
	PermissionAdmin Permission = "admin"
)

var (
	// ErrUnauthorized marks a missing, unknown, or revoked admin token.
	ErrUnauthorized = errors.New("admin token is missing or invalid")
	// ErrForbidden marks a valid token without the required capability.
	ErrForbidden = errors.New("admin token lacks the required capability")
	// ErrInvalidParams marks a moderation request the service refuses to run.
	ErrInvalidParams = errors.New("invalid moderation parameters")
	// ErrInvalidCursor marks a malformed, expired, or filter-mismatched cursor.
	ErrInvalidCursor = errors.New("invalid admin cursor")
)

// Principal is an authenticated operator token.
type Principal struct {
	TokenID      string
	Label        string
	Capabilities []string
}

// Has reports whether the principal may perform an endpoint permission.
func (p *Principal) Has(permission Permission) bool {
	if p == nil {
		return false
	}
	if slices.Contains(p.Capabilities, CapabilityAdmin) {
		return true
	}
	return permission == PermissionRead && slices.Contains(p.Capabilities, CapabilityReadOnly)
}

// TokenConfig is one operator-provisioned token from configuration.
type TokenConfig struct {
	Token        string
	Label        string
	Capabilities []string
}

// HashToken returns the SHA-256 digest stored for an admin bearer token.
// Tokens are operator-generated high-entropy secrets, so a fast digest is
// sufficient; the comparison must still be constant time.
func HashToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

// Store is the data layer the admin service needs.
type Store interface {
	SyncAdminTokens(ctx context.Context, specs []store.AdminTokenSpec, now time.Time) error
	ListActiveAdminTokens(ctx context.Context) ([]store.AdminToken, error)
	CreateReport(ctx context.Context, params store.CreateReportParams) (*store.Report, error)
	ListReports(ctx context.Context, query store.ReportQuery) ([]store.Report, error)
	UpdateReportStatus(ctx context.Context, update store.ReportStatusUpdate) (*store.Report, error)
	ListAdminNests(ctx context.Context, query store.AdminNestQuery) ([]store.Nest, error)
	ModerateNest(ctx context.Context, moderation store.NestModeration) (*store.Nest, error)
}

// adminCursorTTL is how long admin list cursors remain valid.
const adminCursorTTL = 24 * time.Hour

// Options configures the admin service.
type Options struct {
	Store          Store
	Now            func() time.Time
	CursorTTL      time.Duration
	ReportHashSalt []byte
}

// Service authenticates operator tokens and runs moderation actions.
type Service struct {
	store      Store
	now        func() time.Time
	cursorTTL  time.Duration
	reportSalt []byte
}

// New builds an admin service. A non-empty report hash salt is required so
// reporter addresses are never hashed with an empty key.
func New(opts Options) (*Service, error) {
	if len(opts.ReportHashSalt) == 0 {
		return nil, errors.New("report hash salt is required")
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	ttl := opts.CursorTTL
	if ttl <= 0 {
		ttl = adminCursorTTL
	}
	return &Service{
		store:      opts.Store,
		now:        now,
		cursorTTL:  ttl,
		reportSalt: slices.Clone(opts.ReportHashSalt),
	}, nil
}

// Provision hashes the configured tokens and makes the stored active set match
// them. Removing a token from configuration revokes it on the next startup.
func (s *Service) Provision(ctx context.Context, tokens []TokenConfig) error {
	specs := make([]store.AdminTokenSpec, 0, len(tokens))
	for _, token := range tokens {
		if token.Token == "" {
			return errors.New("admin token must not be empty")
		}
		tokenID, err := id.New("adt")
		if err != nil {
			return fmt.Errorf("generate admin token id: %w", err)
		}
		capabilities := token.Capabilities
		if len(capabilities) == 0 {
			capabilities = []string{CapabilityAdmin}
		}
		specs = append(specs, store.AdminTokenSpec{
			ID:           tokenID,
			Hash:         HashToken(token.Token),
			Label:        token.Label,
			Capabilities: slices.Clone(capabilities),
		})
	}
	if err := s.store.SyncAdminTokens(ctx, specs, s.now()); err != nil {
		return fmt.Errorf("sync admin tokens: %w", err)
	}
	return nil
}

// Authenticate resolves a bearer token to a principal. Every active digest is
// compared without early exit so a failed lookup does not reveal which token
// matched or how long a prefix was correct.
func (s *Service) Authenticate(ctx context.Context, token string) (*Principal, error) {
	if token == "" {
		return nil, ErrUnauthorized
	}
	digest := HashToken(token)

	tokens, err := s.store.ListActiveAdminTokens(ctx)
	if err != nil {
		return nil, fmt.Errorf("load admin tokens: %w", err)
	}

	match := -1
	for i := range tokens {
		if subtle.ConstantTimeCompare(digest, tokens[i].Hash) == 1 && match < 0 {
			match = i
		}
	}
	if match < 0 {
		return nil, ErrUnauthorized
	}

	matched := tokens[match]
	return &Principal{
		TokenID:      matched.ID,
		Label:        matched.Label,
		Capabilities: slices.Clone(matched.Capabilities),
	}, nil
}
