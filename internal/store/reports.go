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

// Report status values from the protocol.
const (
	ReportStatusOpen      = "open"
	ReportStatusResolved  = "resolved"
	ReportStatusDismissed = "dismissed"
)

// ErrReportWindow marks an attempt to file a second open report for the same
// source and listing inside the duplicate window.
var ErrReportWindow = errors.New("an open report already exists for this source and listing")

// Report is one abuse report. ReporterHash is internal and is never serialized.
type Report struct {
	ID           string
	NestID       string
	Reason       string
	Details      *string
	ReporterHash []byte
	Status       string
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// CreateReportParams is one report creation request. DuplicateWindow is the
// protocol's per-source and per-listing window for open reports.
type CreateReportParams struct {
	ID              string
	NestID          string
	Reason          string
	Details         *string
	ReporterHash    []byte
	Now             time.Time
	DuplicateWindow time.Duration
}

// CreateReport inserts a report only when the target is publicly visible and
// no open report from the same source exists inside the duplicate window.
// Unknown and delisted listings both return ErrNotFound; a duplicate inside
// the window returns ErrReportWindow.
func (s *Store) CreateReport(ctx context.Context, params CreateReportParams) (*Report, error) {
	if len(params.ReporterHash) != 32 {
		return nil, errors.New("reporter hash must be 32 bytes")
	}
	if params.DuplicateWindow <= 0 {
		return nil, errors.New("duplicate window must be positive")
	}
	cutoff := params.Now.Add(-params.DuplicateWindow)

	report, err := scanReport(s.pool.QueryRow(ctx, `
		INSERT INTO reports (
			id, nest_id, reason, details, reporter_hash, status, created_at, updated_at
		)
		SELECT $1, $2, $3, $4, $5, 'open', $6, $6
		WHERE EXISTS (
			SELECT 1 FROM nests WHERE nest_id = $2 AND status <> 'delisted'
		) AND NOT EXISTS (
			SELECT 1 FROM reports
			WHERE nest_id = $2
			  AND reporter_hash = $5
			  AND status = 'open'
			  AND created_at > $7
		)
		RETURNING id, nest_id, reason, details, reporter_hash, status, created_at, updated_at
	`, params.ID, params.NestID, params.Reason, params.Details, params.ReporterHash, params.Now, cutoff))
	if err == nil {
		return report, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("create report: %w", err)
	}

	var visible bool
	if err := s.pool.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM nests WHERE nest_id = $1 AND status <> 'delisted')
	`, params.NestID).Scan(&visible); err != nil {
		return nil, fmt.Errorf("check report visibility: %w", err)
	}
	if !visible {
		return nil, ErrNotFound
	}
	return nil, ErrReportWindow
}

// ReportQuery is a parsed admin report listing.
type ReportQuery struct {
	Status string
	NestID string
	Limit  int
	After  *ReportKey
}

// ReportKey is the last report of a previous admin page.
type ReportKey struct {
	CreatedAt time.Time
	ID        string
}

// ListReports returns admin reports ordered newest first with the report ID as
// the tie-breaker. It returns at most Limit+1 rows so callers can detect a
// further page.
func (s *Store) ListReports(ctx context.Context, query ReportQuery) ([]Report, error) {
	if query.Limit <= 0 {
		return nil, errors.New("report limit must be positive")
	}

	args := make([]any, 0, 6)
	addArg := func(value any) string {
		args = append(args, value)
		return fmt.Sprintf("$%d", len(args))
	}

	var clauses []string
	if query.Status != "" {
		clauses = append(clauses, "status = "+addArg(query.Status))
	}
	if query.NestID != "" {
		clauses = append(clauses, "nest_id = "+addArg(query.NestID))
	}
	if query.After != nil {
		created := addArg(query.After.CreatedAt)
		id := addArg(query.After.ID)
		clauses = append(clauses, fmt.Sprintf(
			"(created_at < %s OR (created_at = %s AND id > %s))",
			created, created, id,
		))
	}

	statement := `SELECT ` + reportColumns + ` FROM reports`
	if len(clauses) > 0 {
		statement += ` WHERE ` + strings.Join(clauses, " AND ")
	}
	statement += ` ORDER BY created_at DESC, id ASC LIMIT ` + addArg(query.Limit+1)

	rows, err := s.pool.Query(ctx, statement, args...)
	if err != nil {
		return nil, fmt.Errorf("list reports: %w", err)
	}
	defer rows.Close()

	reports := make([]Report, 0, query.Limit+1)
	for rows.Next() {
		report, err := scanReport(rows)
		if err != nil {
			return nil, fmt.Errorf("scan report: %w", err)
		}
		reports = append(reports, *report)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate reports: %w", err)
	}
	return reports, nil
}

// ReportStatusUpdate changes one report status and optionally writes an audit
// row in the same transaction. Unknown report IDs return ErrNotFound.
type ReportStatusUpdate struct {
	ReportID string
	Status   string
	Now      time.Time
	Audit    *AdminAudit
}

// UpdateReportStatus applies a report status transition atomically with its
// audit entry.
func (s *Store) UpdateReportStatus(ctx context.Context, update ReportStatusUpdate) (*Report, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin report update: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	report, err := scanReport(tx.QueryRow(ctx, `
		UPDATE reports SET status = $2, updated_at = $3
		WHERE id = $1
		RETURNING `+reportColumns, update.ReportID, update.Status, update.Now))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("update report: %w", err)
	}
	if update.Audit != nil {
		if err := insertAdminAudit(ctx, tx, *update.Audit); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit report update: %w", err)
	}
	return report, nil
}

const reportColumns = `
	id, nest_id, reason, details, reporter_hash, status, created_at, updated_at`

func scanReport(row rowScanner) (*Report, error) {
	var report Report
	if err := row.Scan(
		&report.ID,
		&report.NestID,
		&report.Reason,
		&report.Details,
		&report.ReporterHash,
		&report.Status,
		&report.CreatedAt,
		&report.UpdatedAt,
	); err != nil {
		return nil, err
	}
	return &report, nil
}
