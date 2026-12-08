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

package admin

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/huginn/huginn-flock/internal/id"
	"github.com/huginn/huginn-flock/internal/store"
)

// Admin API bounds.
const (
	DefaultLimit              = 50
	MaxLimit                  = 100
	MaxCursorSize             = 2048
	MaxModerationReasonLength = 500
)

const (
	cursorVersion        = 1
	nestCursorEndpoint   = "admin-nests-v1"
	reportCursorEndpoint = "admin-reports-v1"
)

// ValidListingStatus reports whether status is a listing status filter value.
func ValidListingStatus(status string) bool {
	switch status {
	case store.StatusListed, store.StatusUnreachable, store.StatusDelisted:
		return true
	default:
		return false
	}
}

// NestListParams is a parsed admin listing request.
type NestListParams struct {
	Status string
	Limit  int
	Cursor string
}

// NestPage is one admin listing page.
type NestPage struct {
	Items   []store.Nest
	Next    string
	HasMore bool
}

// ReportListParams is a parsed admin report request.
type ReportListParams struct {
	Status string
	NestID string
	Limit  int
	Cursor string
}

// ReportPage is one admin report page.
type ReportPage struct {
	Items   []store.Report
	Next    string
	HasMore bool
}

// ModerationParams is one delist or relist request.
type ModerationParams struct {
	NestID string
	Listed bool
	Reason *string
}

// ListNests returns an admin listing page. The cursor is bound to the status
// filter and expires after the configured TTL.
func (s *Service) ListNests(ctx context.Context, params NestListParams) (NestPage, error) {
	if params.Status != "" && !ValidListingStatus(params.Status) {
		return NestPage{}, ErrInvalidParams
	}
	limit, err := normalizeLimit(params.Limit)
	if err != nil {
		return NestPage{}, err
	}

	var after *store.AdminNestKey
	if params.Cursor != "" {
		createdAt, nestID, err := s.decodeCursor(nestCursorEndpoint, params.Status, "", params.Cursor)
		if err != nil {
			return NestPage{}, err
		}
		after = &store.AdminNestKey{CreatedAt: createdAt, NestID: nestID}
	}

	nests, err := s.store.ListAdminNests(ctx, store.AdminNestQuery{
		Status: params.Status,
		Limit:  limit,
		After:  after,
	})
	if err != nil {
		return NestPage{}, fmt.Errorf("list admin nests: %w", err)
	}

	hasMore := len(nests) > limit
	if hasMore {
		nests = nests[:limit]
	}
	page := NestPage{Items: nests, HasMore: hasMore}
	if hasMore && len(nests) > 0 {
		last := nests[len(nests)-1]
		page.Next, err = s.encodeCursor(nestCursorEndpoint, params.Status, "", last.CreatedAt, last.NestID)
		if err != nil {
			return NestPage{}, err
		}
	}
	return page, nil
}

// SetNestListed delists or relists one record and records an audit entry.
func (s *Service) SetNestListed(ctx context.Context, actor string, params ModerationParams) (*store.Nest, error) {
	if actor == "" || !id.HasPrefix("nst", params.NestID) {
		return nil, ErrInvalidParams
	}
	if params.Reason != nil {
		if !utf8.ValidString(*params.Reason) ||
			strings.IndexByte(*params.Reason, 0) >= 0 ||
			utf8.RuneCountInString(*params.Reason) > MaxModerationReasonLength {
			return nil, ErrInvalidParams
		}
	}

	action := "nest.delist"
	if params.Listed {
		action = "nest.relist"
	}
	metadata, err := json.Marshal(struct {
		Listed bool    `json:"listed"`
		Reason *string `json:"reason,omitempty"`
	}{Listed: params.Listed, Reason: params.Reason})
	if err != nil {
		return nil, fmt.Errorf("encode moderation audit: %w", err)
	}
	auditID, err := id.New("aud")
	if err != nil {
		return nil, fmt.Errorf("generate audit id: %w", err)
	}
	now := s.now()

	nest, err := s.store.ModerateNest(ctx, store.NestModeration{
		NestID: params.NestID,
		Listed: params.Listed,
		Now:    now,
		Audit: store.AdminAudit{
			ID:        auditID,
			Actor:     actor,
			Action:    action,
			Target:    params.NestID,
			Metadata:  metadata,
			CreatedAt: now,
		},
	})
	if err != nil {
		return nil, err
	}
	return nest, nil
}

// ListReports returns an admin report page. The cursor is bound to the status
// and listing filters and expires after the configured TTL.
func (s *Service) ListReports(ctx context.Context, params ReportListParams) (ReportPage, error) {
	if params.Status != "" && !ValidReportStatus(params.Status) {
		return ReportPage{}, ErrInvalidParams
	}
	if params.NestID != "" && !id.HasPrefix("nst", params.NestID) {
		return ReportPage{}, ErrInvalidParams
	}
	limit, err := normalizeLimit(params.Limit)
	if err != nil {
		return ReportPage{}, err
	}

	var after *store.ReportKey
	if params.Cursor != "" {
		createdAt, reportID, err := s.decodeCursor(reportCursorEndpoint, params.Status, params.NestID, params.Cursor)
		if err != nil {
			return ReportPage{}, err
		}
		after = &store.ReportKey{CreatedAt: createdAt, ID: reportID}
	}

	reports, err := s.store.ListReports(ctx, store.ReportQuery{
		Status: params.Status,
		NestID: params.NestID,
		Limit:  limit,
		After:  after,
	})
	if err != nil {
		return ReportPage{}, fmt.Errorf("list admin reports: %w", err)
	}

	hasMore := len(reports) > limit
	if hasMore {
		reports = reports[:limit]
	}
	page := ReportPage{Items: reports, HasMore: hasMore}
	if hasMore && len(reports) > 0 {
		last := reports[len(reports)-1]
		page.Next, err = s.encodeCursor(reportCursorEndpoint, params.Status, params.NestID, last.CreatedAt, last.ID)
		if err != nil {
			return ReportPage{}, err
		}
	}
	return page, nil
}

// UpdateReportStatus moves a report between open, resolved, and dismissed and
// records an audit entry.
func (s *Service) UpdateReportStatus(ctx context.Context, actor, reportID, status string) (*store.Report, error) {
	if actor == "" || !id.HasPrefix("rpt", reportID) || !ValidReportStatus(status) {
		return nil, ErrInvalidParams
	}
	metadata, err := json.Marshal(struct {
		Status string `json:"status"`
	}{Status: status})
	if err != nil {
		return nil, fmt.Errorf("encode report audit: %w", err)
	}
	auditID, err := id.New("aud")
	if err != nil {
		return nil, fmt.Errorf("generate audit id: %w", err)
	}
	now := s.now()

	report, err := s.store.UpdateReportStatus(ctx, store.ReportStatusUpdate{
		ReportID: reportID,
		Status:   status,
		Now:      now,
		Audit: &store.AdminAudit{
			ID:        auditID,
			Actor:     actor,
			Action:    "report.update",
			Target:    reportID,
			Metadata:  metadata,
			CreatedAt: now,
		},
	})
	if err != nil {
		return nil, err
	}
	return report, nil
}

func normalizeLimit(limit int) (int, error) {
	if limit == 0 {
		return DefaultLimit, nil
	}
	if limit < 1 || limit > MaxLimit {
		return 0, ErrInvalidParams
	}
	return limit, nil
}

type cursorPayload struct {
	Version   int    `json:"v"`
	Endpoint  string `json:"e"`
	Status    string `json:"st,omitempty"`
	NestID    string `json:"nf,omitempty"`
	ExpiresAt int64  `json:"x"`
	CreatedAt string `json:"t"`
	ID        string `json:"id"`
}

func (s *Service) encodeCursor(endpoint, status, nestFilter string, createdAt time.Time, recordID string) (string, error) {
	raw, err := json.Marshal(cursorPayload{
		Version:   cursorVersion,
		Endpoint:  endpoint,
		Status:    status,
		NestID:    nestFilter,
		ExpiresAt: s.now().Add(s.cursorTTL).Unix(),
		CreatedAt: createdAt.UTC().Format(time.RFC3339Nano),
		ID:        recordID,
	})
	if err != nil {
		return "", fmt.Errorf("encode admin cursor: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

func (s *Service) decodeCursor(endpoint, status, nestFilter, cursor string) (time.Time, string, error) {
	if len(cursor) > MaxCursorSize {
		return time.Time{}, "", ErrInvalidCursor
	}
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return time.Time{}, "", ErrInvalidCursor
	}
	var payload cursorPayload
	if err := json.Unmarshal(raw, &payload); err != nil {
		return time.Time{}, "", ErrInvalidCursor
	}
	if payload.Version != cursorVersion ||
		payload.Endpoint != endpoint ||
		payload.Status != status ||
		payload.NestID != nestFilter ||
		payload.ExpiresAt <= s.now().Unix() {
		return time.Time{}, "", ErrInvalidCursor
	}

	prefix := "nst"
	if endpoint == reportCursorEndpoint {
		prefix = "rpt"
	}
	if !id.HasPrefix(prefix, payload.ID) {
		return time.Time{}, "", ErrInvalidCursor
	}
	createdAt, err := time.Parse(time.RFC3339Nano, payload.CreatedAt)
	if err != nil {
		return time.Time{}, "", ErrInvalidCursor
	}
	return createdAt, payload.ID, nil
}
