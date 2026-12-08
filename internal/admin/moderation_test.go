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
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/huginn/huginn-flock/internal/store"
)

const (
	testNestID   = "nst_01ARZ3NDEKTSV4RRFFQ69G5FAV"
	testReportID = "rpt_01ARZ3NDEKTSV4RRFFQ69G5FAV"
	testOtherID  = "nst_01ARZ3NDEKTSV4RRFFQ69G5FAW"
)

func testNestRow(nestID string, createdAt time.Time) store.Nest {
	return store.Nest{NestID: nestID, CreatedAt: createdAt, Status: store.StatusListed}
}

func TestListNestsPagination(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	fake := &fakeStore{nests: []store.Nest{
		testNestRow(testNestID, now),
		testNestRow(testOtherID, now.Add(-time.Minute)),
		testNestRow("nst_01ARZ3NDEKTSV4RRFFQ69G5FAX", now.Add(-2*time.Minute)),
	}}
	service := newReportService(t, fake, now, "test-report-salt")

	page, err := service.ListNests(context.Background(), NestListParams{
		Status: store.StatusListed,
		Limit:  2,
	})
	if err != nil {
		t.Fatalf("ListNests: %v", err)
	}
	if len(page.Items) != 2 || !page.HasMore || page.Next == "" {
		t.Fatalf("page = %+v", page)
	}
	if fake.nestListQuery.Status != store.StatusListed || fake.nestListQuery.Limit != 2 {
		t.Errorf("query = %+v", fake.nestListQuery)
	}

	if _, err := service.ListNests(context.Background(), NestListParams{
		Status: store.StatusListed,
		Limit:  2,
		Cursor: page.Next,
	}); err != nil {
		t.Fatalf("ListNests cursor: %v", err)
	}
	if fake.nestListQuery.After == nil {
		t.Fatal("cursor did not produce a keyset key")
	}
	if fake.nestListQuery.After.NestID != testOtherID {
		t.Errorf("cursor nest id = %q, want %q", fake.nestListQuery.After.NestID, testOtherID)
	}
}

func TestListNestsDefaultsAndValidation(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	fake := &fakeStore{}
	service := newReportService(t, fake, now, "test-report-salt")

	if _, err := service.ListNests(context.Background(), NestListParams{}); err != nil {
		t.Fatalf("ListNests: %v", err)
	}
	if fake.nestListQuery.Limit != DefaultLimit {
		t.Errorf("default limit = %d, want %d", fake.nestListQuery.Limit, DefaultLimit)
	}

	if _, err := service.ListNests(context.Background(), NestListParams{Status: "online"}); !errors.Is(err, ErrInvalidParams) {
		t.Errorf("invalid status error = %v", err)
	}
	if _, err := service.ListNests(context.Background(), NestListParams{Limit: MaxLimit + 1}); !errors.Is(err, ErrInvalidParams) {
		t.Errorf("invalid limit error = %v", err)
	}
	if _, err := service.ListNests(context.Background(), NestListParams{Cursor: "not-a-cursor"}); !errors.Is(err, ErrInvalidCursor) {
		t.Errorf("invalid cursor error = %v", err)
	}
}

func TestListNestsCursorIsStatusBound(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	fake := &fakeStore{nests: []store.Nest{
		testNestRow(testNestID, now),
		testNestRow(testOtherID, now.Add(-time.Minute)),
	}}
	service := newReportService(t, fake, now, "test-report-salt")

	page, err := service.ListNests(context.Background(), NestListParams{Limit: 1})
	if err != nil {
		t.Fatalf("ListNests: %v", err)
	}
	if page.Next == "" {
		t.Fatal("expected a next cursor")
	}
	if _, err := service.ListNests(context.Background(), NestListParams{
		Limit:  1,
		Status: store.StatusDelisted,
		Cursor: page.Next,
	}); !errors.Is(err, ErrInvalidCursor) {
		t.Fatalf("mismatched cursor error = %v, want ErrInvalidCursor", err)
	}
}

func TestListReportsPagination(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	fake := &fakeStore{reports: []store.Report{
		{ID: testReportID, NestID: testNestID, Status: ReportStatusOpen, CreatedAt: now},
		{ID: "rpt_01ARZ3NDEKTSV4RRFFQ69G5FAW", NestID: testNestID, Status: ReportStatusOpen, CreatedAt: now.Add(-time.Minute)},
	}}
	service := newReportService(t, fake, now, "test-report-salt")

	page, err := service.ListReports(context.Background(), ReportListParams{
		Status: ReportStatusOpen,
		NestID: testNestID,
		Limit:  1,
	})
	if err != nil {
		t.Fatalf("ListReports: %v", err)
	}
	if len(page.Items) != 1 || !page.HasMore || page.Next == "" {
		t.Fatalf("page = %+v", page)
	}
	if fake.reportListQuery.Status != ReportStatusOpen || fake.reportListQuery.NestID != testNestID {
		t.Errorf("query = %+v", fake.reportListQuery)
	}

	if _, err := service.ListReports(context.Background(), ReportListParams{
		Status: ReportStatusOpen,
		NestID: testNestID,
		Limit:  1,
		Cursor: page.Next,
	}); err != nil {
		t.Fatalf("ListReports cursor: %v", err)
	}
	if fake.reportListQuery.After == nil || fake.reportListQuery.After.ID != testReportID {
		t.Errorf("cursor key = %+v", fake.reportListQuery.After)
	}

	if _, err := service.ListReports(context.Background(), ReportListParams{
		Status: ReportStatusOpen,
		NestID: testOtherID,
		Limit:  1,
		Cursor: page.Next,
	}); !errors.Is(err, ErrInvalidCursor) {
		t.Errorf("mismatched nest cursor error = %v", err)
	}
	if _, err := service.ListReports(context.Background(), ReportListParams{Status: "closed"}); !errors.Is(err, ErrInvalidParams) {
		t.Errorf("invalid status error = %v", err)
	}
	if _, err := service.ListReports(context.Background(), ReportListParams{NestID: "bad"}); !errors.Is(err, ErrInvalidParams) {
		t.Errorf("invalid nest id error = %v", err)
	}
}

func TestCursorExpiryAndMalformed(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	current := now
	fake := &fakeStore{}
	service, err := New(Options{
		Store:          fake,
		Now:            func() time.Time { return current },
		CursorTTL:      time.Hour,
		ReportHashSalt: []byte("test-report-salt"),
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	cursor, err := service.encodeCursor(nestCursorEndpoint, "", "", now, testNestID)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	if _, _, err := service.decodeCursor(nestCursorEndpoint, "", "", cursor); err != nil {
		t.Fatalf("decode: %v", err)
	}
	current = now.Add(2 * time.Hour)
	if _, _, err := service.decodeCursor(nestCursorEndpoint, "", "", cursor); !errors.Is(err, ErrInvalidCursor) {
		t.Errorf("expired cursor error = %v", err)
	}

	current = now
	for _, malformed := range []string{"", "!!!!", strings.Repeat("A", MaxCursorSize+1)} {
		if _, _, err := service.decodeCursor(nestCursorEndpoint, "", "", malformed); !errors.Is(err, ErrInvalidCursor) {
			t.Errorf("cursor %q error = %v", malformed, err)
		}
	}
}

func TestSetNestListed(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	reason := "Repeated impersonation reports."
	fake := &fakeStore{moderatedNest: &store.Nest{NestID: testNestID, Status: store.StatusDelisted}}
	service := newReportService(t, fake, now, "test-report-salt")

	nest, err := service.SetNestListed(context.Background(), "adt_01ARZ3NDEKTSV4RRFFQ69G5FAV", ModerationParams{
		NestID: testNestID,
		Listed: false,
		Reason: &reason,
	})
	if err != nil {
		t.Fatalf("SetNestListed: %v", err)
	}
	if nest.Status != store.StatusDelisted {
		t.Errorf("status = %q", nest.Status)
	}
	if fake.moderation.Listed {
		t.Error("moderation listed = true, want false")
	}
	audit := fake.moderation.Audit
	if !strings.HasPrefix(audit.ID, "aud_") {
		t.Errorf("audit id = %q", audit.ID)
	}
	if audit.Actor != "adt_01ARZ3NDEKTSV4RRFFQ69G5FAV" || audit.Action != "nest.delist" || audit.Target != testNestID {
		t.Errorf("audit = %+v", audit)
	}
	if !audit.CreatedAt.Equal(now) {
		t.Errorf("audit time = %s", audit.CreatedAt)
	}
	var metadata map[string]any
	if err := json.Unmarshal(audit.Metadata, &metadata); err != nil {
		t.Fatalf("decode audit metadata: %v", err)
	}
	if metadata["listed"] != false || metadata["reason"] != reason {
		t.Errorf("audit metadata = %v", metadata)
	}

	// Relist uses the relist action and is also idempotent at the store layer.
	if _, err := service.SetNestListed(context.Background(), "adt_01ARZ3NDEKTSV4RRFFQ69G5FAV", ModerationParams{
		NestID: testNestID,
		Listed: true,
	}); err != nil {
		t.Fatalf("SetNestListed relist: %v", err)
	}
	if fake.moderation.Audit.Action != "nest.relist" || !fake.moderation.Listed {
		t.Errorf("relist audit = %+v", fake.moderation)
	}
}

func TestSetNestListedValidationAndErrors(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	longReason := strings.Repeat("x", MaxModerationReasonLength+1)
	tests := []struct {
		name    string
		actor   string
		params  ModerationParams
		wantErr error
	}{
		{name: "empty actor", actor: "", params: ModerationParams{NestID: testNestID}, wantErr: ErrInvalidParams},
		{name: "bad nest id", actor: "adt_x", params: ModerationParams{NestID: "bad"}, wantErr: ErrInvalidParams},
		{
			name:    "reason too long",
			actor:   "adt_01ARZ3NDEKTSV4RRFFQ69G5FAV",
			params:  ModerationParams{NestID: testNestID, Reason: &longReason},
			wantErr: ErrInvalidParams,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := &fakeStore{}
			service := newReportService(t, fake, now, "test-report-salt")
			_, err := service.SetNestListed(context.Background(), tt.actor, tt.params)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("error = %v, want %v", err, tt.wantErr)
			}
			if fake.moderation.Audit.ID != "" {
				t.Error("invalid moderation reached the store")
			}
		})
	}

	for _, wantErr := range []error{store.ErrNotFound, store.ErrConflict} {
		fake := &fakeStore{moderateErr: wantErr}
		service := newReportService(t, fake, now, "test-report-salt")
		_, err := service.SetNestListed(context.Background(), "adt_01ARZ3NDEKTSV4RRFFQ69G5FAV", ModerationParams{
			NestID: testNestID,
		})
		if !errors.Is(err, wantErr) {
			t.Errorf("store error = %v, want %v", err, wantErr)
		}
	}
}

func TestUpdateReportStatus(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	fake := &fakeStore{updatedReport: &store.Report{ID: testReportID, Status: ReportStatusResolved}}
	service := newReportService(t, fake, now, "test-report-salt")

	report, err := service.UpdateReportStatus(context.Background(),
		"adt_01ARZ3NDEKTSV4RRFFQ69G5FAV", testReportID, ReportStatusResolved)
	if err != nil {
		t.Fatalf("UpdateReportStatus: %v", err)
	}
	if report.Status != ReportStatusResolved {
		t.Errorf("status = %q", report.Status)
	}
	if fake.reportUpdate.ReportID != testReportID || fake.reportUpdate.Status != ReportStatusResolved {
		t.Errorf("update = %+v", fake.reportUpdate)
	}
	if fake.reportUpdate.Audit == nil {
		t.Fatal("report update has no audit entry")
	}
	audit := fake.reportUpdate.Audit
	if audit.Action != "report.update" || audit.Target != testReportID ||
		audit.Actor != "adt_01ARZ3NDEKTSV4RRFFQ69G5FAV" {
		t.Errorf("audit = %+v", audit)
	}
	var metadata map[string]any
	if err := json.Unmarshal(audit.Metadata, &metadata); err != nil {
		t.Fatalf("decode audit metadata: %v", err)
	}
	if metadata["status"] != ReportStatusResolved {
		t.Errorf("audit metadata = %v", metadata)
	}

	if _, err := service.UpdateReportStatus(context.Background(), "adt_x", "bad", ReportStatusResolved); !errors.Is(err, ErrInvalidParams) {
		t.Errorf("invalid ids error = %v", err)
	}
	if _, err := service.UpdateReportStatus(context.Background(), "adt_x", testReportID, "closed"); !errors.Is(err, ErrInvalidParams) {
		t.Errorf("invalid status error = %v", err)
	}
	if _, err = service.UpdateReportStatus(context.Background(), "adt_x", testReportID, ReportStatusOpen); err != nil {
		t.Fatalf("UpdateReportStatus: %v", err)
	}
	if fake.reportUpdate.Audit == nil {
		t.Error("valid call did not reach the store")
	}
}

func TestValidListingStatus(t *testing.T) {
	for _, status := range []string{store.StatusListed, store.StatusUnreachable, store.StatusDelisted} {
		if !ValidListingStatus(status) {
			t.Errorf("%q rejected", status)
		}
	}
	if ValidListingStatus("online") || ValidListingStatus("") {
		t.Error("invalid listing status accepted")
	}
}
