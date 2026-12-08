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
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/huginn/huginn-flock/internal/store"
)

func newReportService(t *testing.T, fake *fakeStore, now time.Time, salt string) *Service {
	t.Helper()
	service, err := New(Options{
		Store:          fake,
		Now:            func() time.Time { return now },
		ReportHashSalt: []byte(salt),
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return service
}

func TestFileReport(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	details := "The listing description is unrelated to the nest."
	created := &store.Report{
		ID:        "rpt_01ARZ3NDEKTSV4RRFFQ69G5FAV",
		NestID:    "nst_01ARZ3NDEKTSV4RRFFQ69G5FAV",
		Reason:    "spam",
		Details:   &details,
		Status:    ReportStatusOpen,
		CreatedAt: now,
		UpdatedAt: now,
	}
	fake := &fakeStore{createdReport: created}
	service := newReportService(t, fake, now, "test-report-salt")

	report, err := service.FileReport(context.Background(), FileReportParams{
		NestID:          created.NestID,
		ReporterAddress: "203.0.113.7",
		Reason:          "spam",
		Details:         &details,
	})
	if err != nil {
		t.Fatalf("FileReport: %v", err)
	}
	if report != created {
		t.Error("FileReport did not return the stored report")
	}
	if !strings.HasPrefix(fake.createParams.ID, "rpt_") {
		t.Errorf("report id = %q, want an rpt_ prefix", fake.createParams.ID)
	}
	if fake.createParams.NestID != created.NestID || fake.createParams.Reason != "spam" {
		t.Errorf("store params = %+v", fake.createParams)
	}
	if fake.createParams.DuplicateWindow != ReportDuplicateWindow {
		t.Errorf("duplicate window = %s", fake.createParams.DuplicateWindow)
	}
	if len(fake.createParams.ReporterHash) != 32 {
		t.Errorf("reporter hash length = %d, want 32", len(fake.createParams.ReporterHash))
	}

	mac := hmac.New(sha256.New, []byte("test-report-salt"))
	_, _ = mac.Write([]byte("203.0.113.7"))
	if !bytes.Equal(fake.createParams.ReporterHash, mac.Sum(nil)) {
		t.Error("reporter hash is not the salted HMAC of the address")
	}
}

func TestFileReportValidation(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	longDetails := strings.Repeat("x", MaxReportDetailsLength+1)
	invalidUTF8 := string([]byte{0xff, 0xfe})
	nulDetails := "bad\x00details"

	tests := []struct {
		name    string
		params  FileReportParams
		wantErr error
	}{
		{
			name:    "bad nest id",
			params:  FileReportParams{NestID: "nst_bad", Reason: "spam"},
			wantErr: ErrInvalidParams,
		},
		{
			name:    "empty reason",
			params:  FileReportParams{NestID: "nst_01ARZ3NDEKTSV4RRFFQ69G5FAV", Reason: ""},
			wantErr: ErrInvalidParams,
		},
		{
			name:    "uppercase reason",
			params:  FileReportParams{NestID: "nst_01ARZ3NDEKTSV4RRFFQ69G5FAV", Reason: "Spam"},
			wantErr: ErrInvalidParams,
		},
		{
			name:    "hyphenated reason",
			params:  FileReportParams{NestID: "nst_01ARZ3NDEKTSV4RRFFQ69G5FAV", Reason: "illegal-content"},
			wantErr: ErrInvalidParams,
		},
		{
			name:    "reason too long",
			params:  FileReportParams{NestID: "nst_01ARZ3NDEKTSV4RRFFQ69G5FAV", Reason: strings.Repeat("a", MaxReportReasonLength+1)},
			wantErr: ErrInvalidParams,
		},
		{
			name:    "details too long",
			params:  FileReportParams{NestID: "nst_01ARZ3NDEKTSV4RRFFQ69G5FAV", Reason: "other", Details: &longDetails},
			wantErr: ErrInvalidParams,
		},
		{
			name:    "details invalid utf8",
			params:  FileReportParams{NestID: "nst_01ARZ3NDEKTSV4RRFFQ69G5FAV", Reason: "other", Details: &invalidUTF8},
			wantErr: ErrInvalidParams,
		},
		{
			name:    "details with nul",
			params:  FileReportParams{NestID: "nst_01ARZ3NDEKTSV4RRFFQ69G5FAV", Reason: "other", Details: &nulDetails},
			wantErr: ErrInvalidParams,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := &fakeStore{}
			service := newReportService(t, fake, now, "test-report-salt")
			_, err := service.FileReport(context.Background(), tt.params)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("error = %v, want %v", err, tt.wantErr)
			}
			if fake.createParams.ID != "" {
				t.Error("invalid report reached the store")
			}
		})
	}
}

func TestFileReportPropagatesStoreErrors(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	for _, wantErr := range []error{store.ErrNotFound, store.ErrReportWindow} {
		fake := &fakeStore{createErr: wantErr}
		service := newReportService(t, fake, now, "test-report-salt")
		_, err := service.FileReport(context.Background(), FileReportParams{
			NestID:          "nst_01ARZ3NDEKTSV4RRFFQ69G5FAV",
			ReporterAddress: "203.0.113.7",
			Reason:          "spam",
		})
		if !errors.Is(err, wantErr) {
			t.Errorf("error = %v, want %v", err, wantErr)
		}
	}
}

func TestReportHashIsSalted(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	first := newReportService(t, &fakeStore{}, now, "salt-one")
	second := newReportService(t, &fakeStore{}, now, "salt-two")

	if bytes.Equal(first.hashReporter("203.0.113.7"), second.hashReporter("203.0.113.7")) {
		t.Error("different salts produced the same reporter hash")
	}
	if !bytes.Equal(first.hashReporter("203.0.113.7"), first.hashReporter("203.0.113.7")) {
		t.Error("reporter hash is not stable for the same salt")
	}
	if bytes.Equal(first.hashReporter("203.0.113.7"), first.hashReporter("203.0.113.8")) {
		t.Error("different addresses produced the same reporter hash")
	}
}

func TestNewRequiresReportSalt(t *testing.T) {
	if _, err := New(Options{Store: &fakeStore{}}); err == nil {
		t.Fatal("expected an error for an empty report hash salt")
	}
}

func TestValidReportHelpers(t *testing.T) {
	if !ValidReportReason("illegal_content") || !ValidReportReason("other") || !ValidReportReason("unknown_future_reason") {
		t.Error("valid reason tokens were rejected")
	}
	if ValidReportReason("") || ValidReportReason("Spam") || ValidReportReason("has space") {
		t.Error("invalid reason tokens were accepted")
	}
	if !ValidReportStatus(ReportStatusOpen) || !ValidReportStatus(ReportStatusResolved) ||
		!ValidReportStatus(ReportStatusDismissed) || ValidReportStatus("closed") {
		t.Error("report status validation is wrong")
	}
	valid := ""
	if !ValidReportDetails(nil) || !ValidReportDetails(&valid) {
		t.Error("valid details were rejected")
	}
}
