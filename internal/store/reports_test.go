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
	"bytes"
	"context"
	"errors"
	"testing"
	"time"
)

func reportHash(seed byte) []byte {
	return bytes.Repeat([]byte{seed}, 32)
}

func createReportNest(t *testing.T, store *Store, now time.Time) *Nest {
	t.Helper()
	nest := testNest(now)
	if err := store.CreateNest(context.Background(), nest); err != nil {
		t.Fatalf("CreateNest: %v", err)
	}
	return nest
}

func TestCreateReport(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Millisecond)
	nest := createReportNest(t, store, now)
	details := "The listing description is unrelated to the nest."

	params := CreateReportParams{
		ID:              "rpt_01ARZ3NDEKTSV4RRFFQ69G5FAV",
		NestID:          nest.NestID,
		Reason:          "spam",
		Details:         &details,
		ReporterHash:    reportHash(1),
		Now:             now,
		DuplicateWindow: 24 * time.Hour,
	}
	report, err := store.CreateReport(ctx, params)
	if err != nil {
		t.Fatalf("CreateReport: %v", err)
	}
	if report.ID != params.ID || report.NestID != nest.NestID || report.Reason != "spam" {
		t.Errorf("report = %+v", report)
	}
	if report.Status != ReportStatusOpen {
		t.Errorf("status = %q, want open", report.Status)
	}
	if report.Details == nil || *report.Details != details {
		t.Errorf("details = %v", report.Details)
	}
	if !bytes.Equal(report.ReporterHash, params.ReporterHash) {
		t.Error("stored reporter hash differs")
	}
	if !report.CreatedAt.Equal(now) || !report.UpdatedAt.Equal(now) {
		t.Errorf("timestamps = %s, %s", report.CreatedAt, report.UpdatedAt)
	}

	// A second open report from the same source inside the window is refused.
	params.ID = "rpt_01ARZ3NDEKTSV4RRFFQ69G5FAW"
	params.Now = now.Add(time.Hour)
	if _, err := store.CreateReport(ctx, params); !errors.Is(err, ErrReportWindow) {
		t.Fatalf("second report error = %v, want ErrReportWindow", err)
	}

	// After the window a new open report is allowed.
	params.ID = "rpt_01ARZ3NDEKTSV4RRFFQ69G5FAX"
	params.Now = now.Add(24*time.Hour + time.Second)
	if _, err := store.CreateReport(ctx, params); err != nil {
		t.Fatalf("report after window: %v", err)
	}

	// A resolved report does not block a new one inside the window.
	params.ID = "rpt_01ARZ3NDEKTSV4RRFFQ69G5FAY"
	params.ReporterHash = reportHash(2)
	params.Now = now.Add(2 * time.Hour)
	if _, err := store.CreateReport(ctx, params); err != nil {
		t.Fatalf("create report for second source: %v", err)
	}
	if _, err := store.UpdateReportStatus(ctx, ReportStatusUpdate{
		ReportID: params.ID,
		Status:   ReportStatusResolved,
		Now:      now.Add(3 * time.Hour),
	}); err != nil {
		t.Fatalf("UpdateReportStatus: %v", err)
	}
	params.ID = "rpt_01ARZ3NDEKTSV4RRFFQ69G5FAZ"
	params.Now = now.Add(4 * time.Hour)
	if _, err := store.CreateReport(ctx, params); err != nil {
		t.Fatalf("report after resolution: %v", err)
	}
}

func TestCreateReportRejectsHiddenListings(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Millisecond)
	nest := createReportNest(t, store, now)

	params := CreateReportParams{
		ID:              "rpt_01ARZ3NDEKTSV4RRFFQ69G5FAV",
		NestID:          "nst_01ARZ3NDEKTSV4RRFFQ69G5FAZ",
		Reason:          "spam",
		ReporterHash:    reportHash(1),
		Now:             now,
		DuplicateWindow: 24 * time.Hour,
	}
	if _, err := store.CreateReport(ctx, params); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown listing error = %v, want ErrNotFound", err)
	}

	if _, err := store.Pool().Exec(ctx, `UPDATE nests SET status = 'delisted' WHERE nest_id = $1`, nest.NestID); err != nil {
		t.Fatalf("delist: %v", err)
	}
	params.NestID = nest.NestID
	if _, err := store.CreateReport(ctx, params); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delisted listing error = %v, want ErrNotFound", err)
	}
}

func TestListReports(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Millisecond)
	first := createReportNest(t, store, now)
	second := testNest(now.Add(time.Minute))
	second.NestID = "nst_01ARZ3NDEKTSV4RRFFQ69G5FAW"
	second.URL = "https://second.example.test"
	if err := store.CreateNest(ctx, second); err != nil {
		t.Fatalf("CreateNest second: %v", err)
	}

	times := []time.Time{now, now.Add(time.Second), now.Add(2 * time.Second)}
	ids := []string{
		"rpt_01ARZ3NDEKTSV4RRFFQ69G5FAV",
		"rpt_01ARZ3NDEKTSV4RRFFQ69G5FAW",
		"rpt_01ARZ3NDEKTSV4RRFFQ69G5FAX",
	}
	for i, id := range ids {
		nestID := first.NestID
		if i == 2 {
			nestID = second.NestID
		}
		if _, err := store.CreateReport(ctx, CreateReportParams{
			ID:              id,
			NestID:          nestID,
			Reason:          "spam",
			ReporterHash:    reportHash(byte(i + 1)),
			Now:             times[i],
			DuplicateWindow: 24 * time.Hour,
		}); err != nil {
			t.Fatalf("create report %d: %v", i, err)
		}
	}

	reports, err := store.ListReports(ctx, ReportQuery{Limit: 10})
	if err != nil {
		t.Fatalf("ListReports: %v", err)
	}
	if len(reports) != 3 {
		t.Fatalf("reports = %d, want 3", len(reports))
	}
	if reports[0].ID != ids[2] || reports[1].ID != ids[1] || reports[2].ID != ids[0] {
		t.Errorf("order = %q, %q, %q", reports[0].ID, reports[1].ID, reports[2].ID)
	}

	filtered, err := store.ListReports(ctx, ReportQuery{Limit: 10, NestID: second.NestID})
	if err != nil {
		t.Fatalf("ListReports by nest: %v", err)
	}
	if len(filtered) != 1 || filtered[0].ID != ids[2] {
		t.Errorf("nest filter = %+v", filtered)
	}

	if _, err := store.UpdateReportStatus(ctx, ReportStatusUpdate{
		ReportID: ids[0],
		Status:   ReportStatusDismissed,
		Now:      now.Add(time.Minute),
	}); err != nil {
		t.Fatalf("UpdateReportStatus: %v", err)
	}
	dismissed, err := store.ListReports(ctx, ReportQuery{Limit: 10, Status: ReportStatusDismissed})
	if err != nil {
		t.Fatalf("ListReports by status: %v", err)
	}
	if len(dismissed) != 1 || dismissed[0].ID != ids[0] {
		t.Errorf("status filter = %+v", dismissed)
	}

	// limit+1 probing and the keyset predicate.
	page, err := store.ListReports(ctx, ReportQuery{Limit: 1})
	if err != nil {
		t.Fatalf("ListReports page: %v", err)
	}
	if len(page) != 2 {
		t.Fatalf("page rows = %d, want 2", len(page))
	}
	next, err := store.ListReports(ctx, ReportQuery{
		Limit: 10,
		After: &ReportKey{CreatedAt: page[1].CreatedAt, ID: page[1].ID},
	})
	if err != nil {
		t.Fatalf("ListReports after: %v", err)
	}
	if len(next) != 1 || next[0].ID != ids[0] {
		t.Errorf("keyset page = %+v", next)
	}
}

func TestUpdateReportStatusWritesAudit(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Millisecond)
	nest := createReportNest(t, store, now)

	const reportID = "rpt_01ARZ3NDEKTSV4RRFFQ69G5FAV"
	if _, err := store.CreateReport(ctx, CreateReportParams{
		ID:              reportID,
		NestID:          nest.NestID,
		Reason:          "spam",
		ReporterHash:    reportHash(1),
		Now:             now,
		DuplicateWindow: 24 * time.Hour,
	}); err != nil {
		t.Fatalf("CreateReport: %v", err)
	}

	audit := &AdminAudit{
		ID:        "aud_01ARZ3NDEKTSV4RRFFQ69G5FAV",
		Actor:     "adt_01ARZ3NDEKTSV4RRFFQ69G5FAV",
		Action:    "report.resolve",
		Target:    reportID,
		Metadata:  []byte(`{"status":"resolved"}`),
		CreatedAt: now.Add(time.Minute),
	}
	report, err := store.UpdateReportStatus(ctx, ReportStatusUpdate{
		ReportID: reportID,
		Status:   ReportStatusResolved,
		Now:      now.Add(time.Minute),
		Audit:    audit,
	})
	if err != nil {
		t.Fatalf("UpdateReportStatus: %v", err)
	}
	if report.Status != ReportStatusResolved {
		t.Errorf("status = %q, want resolved", report.Status)
	}
	var auditCount int
	if err := store.Pool().QueryRow(ctx, `SELECT count(*) FROM admin_audit WHERE target = $1`, reportID).Scan(&auditCount); err != nil {
		t.Fatalf("count audit: %v", err)
	}
	if auditCount != 1 {
		t.Errorf("audit rows = %d, want 1", auditCount)
	}

	if _, err := store.UpdateReportStatus(ctx, ReportStatusUpdate{
		ReportID: "rpt_01ARZ3NDEKTSV4RRFFQ69G5FAZ",
		Status:   ReportStatusResolved,
		Now:      now,
		Audit:    audit,
	}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown report error = %v, want ErrNotFound", err)
	}
	if err := store.Pool().QueryRow(ctx, `SELECT count(*) FROM admin_audit`).Scan(&auditCount); err != nil {
		t.Fatalf("count audit: %v", err)
	}
	if auditCount != 1 {
		t.Errorf("audit rows after failed update = %d, want 1", auditCount)
	}
}

func TestReportsSurviveNestDeletion(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Millisecond)
	nest := createReportNest(t, store, now)

	const reportID = "rpt_01ARZ3NDEKTSV4RRFFQ69G5FAV"
	if _, err := store.CreateReport(ctx, CreateReportParams{
		ID:              reportID,
		NestID:          nest.NestID,
		Reason:          "spam",
		ReporterHash:    reportHash(1),
		Now:             now,
		DuplicateWindow: 24 * time.Hour,
	}); err != nil {
		t.Fatalf("CreateReport: %v", err)
	}
	if _, err := store.Pool().Exec(ctx, `DELETE FROM nests WHERE nest_id = $1`, nest.NestID); err != nil {
		t.Fatalf("delete nest: %v", err)
	}
	reports, err := store.ListReports(ctx, ReportQuery{Limit: 10, NestID: nest.NestID})
	if err != nil {
		t.Fatalf("ListReports: %v", err)
	}
	if len(reports) != 1 || reports[0].ID != reportID {
		t.Fatalf("reports after nest deletion = %+v", reports)
	}
}
