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

package http

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v3"

	"github.com/huginn/huginn-flock/internal/admin"
	"github.com/huginn/huginn-flock/internal/store"
)

type fakeAdmin struct {
	report *store.Report
	err    error
	params admin.FileReportParams
	calls  int

	principal *admin.Principal
	authErr   error
	tokenSeen string

	nestParams    admin.NestListParams
	nestPage      admin.NestPage
	nestListErr   error
	actorSeen     string
	moderation    admin.ModerationParams
	moderatedNest *store.Nest
	moderateErr   error

	reportParams    admin.ReportListParams
	reportPage      admin.ReportPage
	reportListErr   error
	reportIDSeen    string
	reportStatus    string
	updatedReport   *store.Report
	reportUpdateErr error
}

func (f *fakeAdmin) FileReport(_ context.Context, params admin.FileReportParams) (*store.Report, error) {
	f.calls++
	f.params = params
	return f.report, f.err
}

func (f *fakeAdmin) Authenticate(_ context.Context, token string) (*admin.Principal, error) {
	f.tokenSeen = token
	if f.authErr != nil {
		return nil, f.authErr
	}
	if f.principal != nil {
		return f.principal, nil
	}
	return fullPrincipal(), nil
}

func (f *fakeAdmin) ListNests(_ context.Context, params admin.NestListParams) (admin.NestPage, error) {
	f.nestParams = params
	return f.nestPage, f.nestListErr
}

func (f *fakeAdmin) SetNestListed(_ context.Context, actor string, params admin.ModerationParams) (*store.Nest, error) {
	f.actorSeen = actor
	f.moderation = params
	return f.moderatedNest, f.moderateErr
}

func (f *fakeAdmin) ListReports(_ context.Context, params admin.ReportListParams) (admin.ReportPage, error) {
	f.reportParams = params
	return f.reportPage, f.reportListErr
}

func (f *fakeAdmin) UpdateReportStatus(_ context.Context, actor, reportID, status string) (*store.Report, error) {
	f.actorSeen = actor
	f.reportIDSeen = reportID
	f.reportStatus = status
	return f.updatedReport, f.reportUpdateErr
}

func fullPrincipal() *admin.Principal {
	return &admin.Principal{
		TokenID:      "adt_01ARZ3NDEKTSV4RRFFQ69G5FAV",
		Label:        "primary",
		Capabilities: []string{admin.CapabilityAdmin},
	}
}

func readOnlyPrincipal() *admin.Principal {
	return &admin.Principal{
		TokenID:      "adt_01ARZ3NDEKTSV4RRFFQ69G5FAW",
		Label:        "dashboards",
		Capabilities: []string{admin.CapabilityReadOnly},
	}
}

func newReportsApp(t *testing.T, moderation Admin) *fiber.App {
	t.Helper()
	return New(Options{Name: "Test Flock", Admin: moderation})
}

func goldenReport() *store.Report {
	details := "The listing description is unrelated to the nest."
	created := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	return &store.Report{
		ID:        "rpt_01ARZ3NDEKTSV4RRFFQ69G5FAV",
		NestID:    "nst_01ARZ3NDEKTSV4RRFFQ69G5FAV",
		Reason:    "spam",
		Details:   &details,
		Status:    store.ReportStatusOpen,
		CreatedAt: created,
		UpdatedAt: created,
	}
}

func TestCreateReportHTTP(t *testing.T) {
	moderation := &fakeAdmin{report: goldenReport()}
	app := newReportsApp(t, moderation)

	resp, err := app.Test(jsonRequest(http.MethodPost,
		"/api/v1/nests/nst_01ARZ3NDEKTSV4RRFFQ69G5FAV/reports",
		`{"reason":"spam","details":"The listing description is unrelated to the nest."}`))
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer closeResponse(t, resp.Body)

	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("status = %d, want 201", resp.StatusCode)
	}
	if moderation.calls != 1 {
		t.Fatalf("calls = %d, want 1", moderation.calls)
	}
	if moderation.params.NestID != "nst_01ARZ3NDEKTSV4RRFFQ69G5FAV" || moderation.params.Reason != "spam" {
		t.Errorf("params = %+v", moderation.params)
	}
	if moderation.params.Details == nil || *moderation.params.Details != "The listing description is unrelated to the nest." {
		t.Errorf("details = %v", moderation.params.Details)
	}

	var raw map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if _, exists := raw["reporter_hash"]; exists {
		t.Error("response exposes the reporter hash")
	}
}

func TestReportMatchesGoldenFixture(t *testing.T) {
	encoded, err := json.Marshal(reportFromStore(goldenReport()))
	if err != nil {
		t.Fatalf("marshal report: %v", err)
	}
	raw, err := os.ReadFile("../../spec/fixtures/golden/flock/report.json")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	var got, want map[string]any
	if err := json.Unmarshal(encoded, &got); err != nil {
		t.Fatalf("decode report: %v", err)
	}
	if err := json.Unmarshal(raw, &want); err != nil {
		t.Fatalf("decode fixture: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("report JSON does not match the golden fixture:\n got: %s\nwant: %s", encoded, raw)
	}
}

func TestCreateReportValidation(t *testing.T) {
	detailsTooLong := strings.Repeat("x", admin.MaxReportDetailsLength+1)
	bodyTooLong, err := json.Marshal(map[string]any{"reason": "spam", "details": detailsTooLong})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	tests := []struct {
		name       string
		path       string
		body       string
		wantStatus int
		wantCode   string
	}{
		{
			name:       "bad nest id",
			path:       "/api/v1/nests/bad/reports",
			body:       `{"reason":"spam"}`,
			wantStatus: http.StatusBadRequest,
			wantCode:   CodeInvalidRequest,
		},
		{
			name:       "missing reason",
			path:       "/api/v1/nests/nst_01ARZ3NDEKTSV4RRFFQ69G5FAV/reports",
			body:       `{"details":"no reason"}`,
			wantStatus: http.StatusBadRequest,
			wantCode:   CodeInvalidRequest,
		},
		{
			name:       "uppercase reason",
			path:       "/api/v1/nests/nst_01ARZ3NDEKTSV4RRFFQ69G5FAV/reports",
			body:       `{"reason":"Spam"}`,
			wantStatus: http.StatusBadRequest,
			wantCode:   CodeInvalidRequest,
		},
		{
			name:       "details too long",
			path:       "/api/v1/nests/nst_01ARZ3NDEKTSV4RRFFQ69G5FAV/reports",
			body:       string(bodyTooLong),
			wantStatus: http.StatusBadRequest,
			wantCode:   CodeInvalidRequest,
		},
		{
			name:       "malformed json",
			path:       "/api/v1/nests/nst_01ARZ3NDEKTSV4RRFFQ69G5FAV/reports",
			body:       `{`,
			wantStatus: http.StatusBadRequest,
			wantCode:   CodeInvalidRequest,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			moderation := &fakeAdmin{report: goldenReport()}
			app := newReportsApp(t, moderation)
			resp, err := app.Test(jsonRequest(http.MethodPost, tt.path, tt.body))
			if err != nil {
				t.Fatalf("request: %v", err)
			}
			defer closeResponse(t, resp.Body)
			if resp.StatusCode != tt.wantStatus {
				t.Fatalf("status = %d, want %d", resp.StatusCode, tt.wantStatus)
			}
			detail := decodeEnvelope(t, resp.Body)
			if detail.Code != tt.wantCode {
				t.Errorf("code = %q, want %q", detail.Code, tt.wantCode)
			}
			if moderation.calls != 0 {
				t.Error("invalid report reached the service")
			}
		})
	}
}

func TestCreateReportMapsStoreErrors(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
		wantRetry  string
	}{
		{
			name:       "unknown or delisted",
			err:        store.ErrNotFound,
			wantStatus: http.StatusNotFound,
			wantCode:   CodeNotFound,
		},
		{
			name:       "duplicate window",
			err:        store.ErrReportWindow,
			wantStatus: http.StatusTooManyRequests,
			wantCode:   CodeRateLimited,
			wantRetry:  "86400",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			app := newReportsApp(t, &fakeAdmin{err: tt.err})
			resp, err := app.Test(jsonRequest(http.MethodPost,
				"/api/v1/nests/nst_01ARZ3NDEKTSV4RRFFQ69G5FAV/reports",
				`{"reason":"spam"}`))
			if err != nil {
				t.Fatalf("request: %v", err)
			}
			defer closeResponse(t, resp.Body)

			if resp.StatusCode != tt.wantStatus {
				t.Fatalf("status = %d, want %d", resp.StatusCode, tt.wantStatus)
			}
			detail := decodeEnvelope(t, resp.Body)
			if detail.Code != tt.wantCode {
				t.Errorf("code = %q, want %q", detail.Code, tt.wantCode)
			}
			if tt.wantRetry != "" {
				if got := resp.Header.Get("Retry-After"); got != tt.wantRetry {
					t.Errorf("Retry-After = %q, want %q", got, tt.wantRetry)
				}
				retry, ok := detail.Details["retry_after"].(float64)
				if !ok || int(retry) != 86400 {
					t.Errorf("details.retry_after = %v", detail.Details["retry_after"])
				}
			}
		})
	}
}

func TestCreateReportModerationUnavailable(t *testing.T) {
	app := newReportsApp(t, nil)
	resp, err := app.Test(jsonRequest(http.MethodPost,
		"/api/v1/nests/nst_01ARZ3NDEKTSV4RRFFQ69G5FAV/reports",
		`{"reason":"spam"}`))
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer closeResponse(t, resp.Body)

	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", resp.StatusCode)
	}
	if detail := decodeEnvelope(t, resp.Body); detail.Code != CodeUnavailable {
		t.Errorf("code = %q", detail.Code)
	}
}

func TestCreateReportRejectsNonJSON(t *testing.T) {
	app := newReportsApp(t, &fakeAdmin{report: goldenReport()})
	req := httptest.NewRequest(http.MethodPost,
		"/api/v1/nests/nst_01ARZ3NDEKTSV4RRFFQ69G5FAV/reports",
		strings.NewReader(`{"reason":"spam"}`))
	req.Header.Set("Content-Type", "text/plain")
	resp, err := app.Test(req)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer closeResponse(t, resp.Body)
	if resp.StatusCode != http.StatusUnsupportedMediaType {
		t.Fatalf("status = %d, want 415", resp.StatusCode)
	}
}
