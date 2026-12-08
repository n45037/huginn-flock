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
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v3"

	"github.com/huginn/huginn-flock/internal/admin"
	"github.com/huginn/huginn-flock/internal/store"
)

const testNestID = "nst_01ARZ3NDEKTSV4RRFFQ69G5FAV"

func newAdminApp(t *testing.T, moderation Admin) *fiber.App {
	t.Helper()
	return New(Options{Name: "Test Flock", Admin: moderation})
}

func adminRequest(method, path, body, token string) *http.Request {
	req := jsonRequest(method, path, body)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	return req
}

func TestAdminAuth(t *testing.T) {
	tests := []struct {
		name       string
		moderation Admin
		request    *http.Request
		wantStatus int
		wantCode   string
	}{
		{
			name:       "missing token",
			moderation: &fakeAdmin{principal: fullPrincipal()},
			request:    httptest.NewRequest(http.MethodGet, "/api/v1/admin/nests", nil),
			wantStatus: http.StatusUnauthorized,
			wantCode:   CodeUnauthorized,
		},
		{
			name:       "wrong scheme",
			moderation: &fakeAdmin{principal: fullPrincipal()},
			request: func() *http.Request {
				req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/nests", nil)
				req.Header.Set("Authorization", "Basic abc")
				return req
			}(),
			wantStatus: http.StatusUnauthorized,
			wantCode:   CodeUnauthorized,
		},
		{
			name:       "invalid token",
			moderation: &fakeAdmin{authErr: admin.ErrUnauthorized},
			request:    adminRequest(http.MethodGet, "/api/v1/admin/nests", "", "bad"),
			wantStatus: http.StatusUnauthorized,
			wantCode:   CodeUnauthorized,
		},
		{
			name:       "authentication failure",
			moderation: &fakeAdmin{authErr: errors.New("database down")},
			request:    adminRequest(http.MethodGet, "/api/v1/admin/nests", "", "token"),
			wantStatus: http.StatusInternalServerError,
			wantCode:   CodeInternal,
		},
		{
			name:       "read-only token can list",
			moderation: &fakeAdmin{principal: readOnlyPrincipal()},
			request:    adminRequest(http.MethodGet, "/api/v1/admin/nests", "", "token"),
			wantStatus: http.StatusOK,
		},
		{
			name:       "read-only token cannot moderate",
			moderation: &fakeAdmin{principal: readOnlyPrincipal()},
			request: adminRequest(http.MethodPatch,
				"/api/v1/admin/nests/"+testNestID, `{"listed":false}`, "token"),
			wantStatus: http.StatusForbidden,
			wantCode:   CodeForbidden,
		},
		{
			name:       "no admin service",
			moderation: nil,
			request:    adminRequest(http.MethodGet, "/api/v1/admin/nests", "", "token"),
			wantStatus: http.StatusServiceUnavailable,
			wantCode:   CodeUnavailable,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			app := newAdminApp(t, tt.moderation)
			resp, err := app.Test(tt.request)
			if err != nil {
				t.Fatalf("request: %v", err)
			}
			defer closeResponse(t, resp.Body)

			if resp.StatusCode != tt.wantStatus {
				t.Fatalf("status = %d, want %d", resp.StatusCode, tt.wantStatus)
			}
			if got := resp.Header.Get("Cache-Control"); got != "no-store" {
				t.Errorf("Cache-Control = %q, want no-store", got)
			}
			if tt.wantCode != "" {
				detail := decodeEnvelope(t, resp.Body)
				if detail.Code != tt.wantCode {
					t.Errorf("code = %q, want %q", detail.Code, tt.wantCode)
				}
			}
		})
	}
}

func TestAdminBearerTokenForwarded(t *testing.T) {
	moderation := &fakeAdmin{principal: fullPrincipal()}
	app := newAdminApp(t, moderation)
	resp, err := app.Test(adminRequest(http.MethodGet, "/api/v1/admin/nests", "", "operator-token"))
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer closeResponse(t, resp.Body)
	if moderation.tokenSeen != "operator-token" {
		t.Errorf("token seen = %q", moderation.tokenSeen)
	}
}

func TestAdminListNestsHTTP(t *testing.T) {
	nest := fullNest()
	nest.Status = store.StatusDelisted
	moderation := &fakeAdmin{
		principal: fullPrincipal(),
		nestPage: admin.NestPage{
			Items:   []store.Nest{*nest},
			Next:    "next-cursor",
			HasMore: true,
		},
	}
	app := newAdminApp(t, moderation)

	resp, err := app.Test(adminRequest(http.MethodGet,
		"/api/v1/admin/nests?status=delisted&limit=10&cursor=previous", "", "token"))
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer closeResponse(t, resp.Body)

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if got := resp.Header.Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", got)
	}
	if moderation.nestParams.Status != store.StatusDelisted || moderation.nestParams.Limit != 10 ||
		moderation.nestParams.Cursor != "previous" {
		t.Errorf("params = %+v", moderation.nestParams)
	}

	var body listingListResponse
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(body.Items) != 1 || body.Items[0].NestID != nest.NestID || body.Items[0].Status != store.StatusDelisted {
		t.Errorf("items = %+v", body.Items)
	}
	if body.Page.Next == nil || *body.Page.Next != "next-cursor" || body.Page.Prev != nil || !body.Page.HasMore {
		t.Errorf("page = %+v", body.Page)
	}
}

func TestAdminListNestsValidation(t *testing.T) {
	tests := []struct {
		path     string
		wantCode string
	}{
		{path: "/api/v1/admin/nests?status=online", wantCode: CodeInvalidRequest},
		{path: "/api/v1/admin/nests?limit=0", wantCode: CodeInvalidRequest},
		{path: "/api/v1/admin/nests?limit=101", wantCode: CodeInvalidRequest},
		{path: "/api/v1/admin/nests?limit=1&limit=2", wantCode: CodeInvalidRequest},
		{path: "/api/v1/admin/nests?cursor=", wantCode: CodeInvalidCursor},
	}
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			moderation := &fakeAdmin{principal: fullPrincipal()}
			app := newAdminApp(t, moderation)
			resp, err := app.Test(adminRequest(http.MethodGet, tt.path, "", "token"))
			if err != nil {
				t.Fatalf("request: %v", err)
			}
			defer closeResponse(t, resp.Body)
			if resp.StatusCode != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400", resp.StatusCode)
			}
			detail := decodeEnvelope(t, resp.Body)
			if detail.Code != tt.wantCode {
				t.Errorf("code = %q, want %q", detail.Code, tt.wantCode)
			}
			if moderation.nestParams.Status != "" || moderation.nestParams.Limit != 0 {
				t.Error("invalid request reached the service")
			}
		})
	}
}

func TestAdminModerateNestHTTP(t *testing.T) {
	reason := "Repeated impersonation reports."
	nest := fullNest()
	nest.Status = store.StatusDelisted
	moderation := &fakeAdmin{principal: fullPrincipal(), moderatedNest: nest}
	app := newAdminApp(t, moderation)

	resp, err := app.Test(adminRequest(http.MethodPatch,
		"/api/v1/admin/nests/"+testNestID,
		`{"listed":false,"reason":"Repeated impersonation reports."}`, "token"))
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer closeResponse(t, resp.Body)

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if moderation.actorSeen != "adt_01ARZ3NDEKTSV4RRFFQ69G5FAV" {
		t.Errorf("actor = %q", moderation.actorSeen)
	}
	if moderation.moderation.NestID != testNestID || moderation.moderation.Listed ||
		moderation.moderation.Reason == nil || *moderation.moderation.Reason != reason {
		t.Errorf("moderation = %+v", moderation.moderation)
	}
	var body listingResponse
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.Status != store.StatusDelisted {
		t.Errorf("status = %q, want delisted", body.Status)
	}
}

func TestAdminModerateNestValidationAndErrors(t *testing.T) {
	tests := []struct {
		name       string
		path       string
		body       string
		listErr    error
		wantStatus int
		wantCode   string
	}{
		{
			name:       "missing listed",
			path:       "/api/v1/admin/nests/" + testNestID,
			body:       `{"reason":"test"}`,
			wantStatus: http.StatusBadRequest,
			wantCode:   CodeInvalidRequest,
		},
		{
			name:       "bad nest id",
			path:       "/api/v1/admin/nests/bad",
			body:       `{"listed":false}`,
			wantStatus: http.StatusBadRequest,
			wantCode:   CodeInvalidRequest,
		},
		{
			name:       "reason too long",
			path:       "/api/v1/admin/nests/" + testNestID,
			body:       `{"listed":false,"reason":"` + strings.Repeat("x", admin.MaxModerationReasonLength+1) + `"}`,
			wantStatus: http.StatusBadRequest,
			wantCode:   CodeInvalidRequest,
		},
		{
			name:       "not found",
			path:       "/api/v1/admin/nests/" + testNestID,
			body:       `{"listed":false}`,
			listErr:    store.ErrNotFound,
			wantStatus: http.StatusNotFound,
			wantCode:   CodeNotFound,
		},
		{
			name:       "url conflict",
			path:       "/api/v1/admin/nests/" + testNestID,
			body:       `{"listed":true}`,
			listErr:    store.ErrConflict,
			wantStatus: http.StatusConflict,
			wantCode:   CodeConflict,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			moderation := &fakeAdmin{principal: fullPrincipal(), moderateErr: tt.listErr}
			app := newAdminApp(t, moderation)
			resp, err := app.Test(adminRequest(http.MethodPatch, tt.path, tt.body, "token"))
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
		})
	}
}

func TestAdminListReportsHTTP(t *testing.T) {
	moderation := &fakeAdmin{
		principal: fullPrincipal(),
		reportPage: admin.ReportPage{
			Items: []store.Report{*goldenReport()},
		},
	}
	app := newAdminApp(t, moderation)

	resp, err := app.Test(adminRequest(http.MethodGet,
		"/api/v1/admin/reports?status=open&nest_id="+testNestID+"&limit=5", "", "token"))
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer closeResponse(t, resp.Body)

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if moderation.reportParams.Status != store.ReportStatusOpen ||
		moderation.reportParams.NestID != testNestID || moderation.reportParams.Limit != 5 {
		t.Errorf("params = %+v", moderation.reportParams)
	}
	var body reportListResponse
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(body.Items) != 1 || body.Items[0].ID != "rpt_01ARZ3NDEKTSV4RRFFQ69G5FAV" {
		t.Errorf("items = %+v", body.Items)
	}
	if body.Page.Next != nil || body.Page.Prev != nil || body.Page.HasMore {
		t.Errorf("page = %+v", body.Page)
	}
}

func TestAdminListReportsValidation(t *testing.T) {
	tests := []struct {
		path     string
		wantCode string
	}{
		{path: "/api/v1/admin/reports?status=closed", wantCode: CodeInvalidRequest},
		{path: "/api/v1/admin/reports?nest_id=bad", wantCode: CodeInvalidRequest},
		{path: "/api/v1/admin/reports?limit=-1", wantCode: CodeInvalidRequest},
		{path: "/api/v1/admin/reports?cursor=", wantCode: CodeInvalidCursor},
	}
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			app := newAdminApp(t, &fakeAdmin{principal: fullPrincipal()})
			resp, err := app.Test(adminRequest(http.MethodGet, tt.path, "", "token"))
			if err != nil {
				t.Fatalf("request: %v", err)
			}
			defer closeResponse(t, resp.Body)
			if resp.StatusCode != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400", resp.StatusCode)
			}
			if detail := decodeEnvelope(t, resp.Body); detail.Code != tt.wantCode {
				t.Errorf("code = %q, want %q", detail.Code, tt.wantCode)
			}
		})
	}
}

func TestAdminUpdateReportHTTP(t *testing.T) {
	updated := goldenReport()
	updated.Status = store.ReportStatusResolved
	moderation := &fakeAdmin{principal: fullPrincipal(), updatedReport: updated}
	app := newAdminApp(t, moderation)

	resp, err := app.Test(adminRequest(http.MethodPatch,
		"/api/v1/admin/reports/rpt_01ARZ3NDEKTSV4RRFFQ69G5FAV",
		`{"status":"resolved"}`, "token"))
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer closeResponse(t, resp.Body)

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if moderation.actorSeen != "adt_01ARZ3NDEKTSV4RRFFQ69G5FAV" ||
		moderation.reportIDSeen != "rpt_01ARZ3NDEKTSV4RRFFQ69G5FAV" ||
		moderation.reportStatus != store.ReportStatusResolved {
		t.Errorf("service call = %+v", moderation)
	}
	var body reportResponse
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.Status != store.ReportStatusResolved {
		t.Errorf("status = %q", body.Status)
	}
}

func TestAdminUpdateReportValidationAndErrors(t *testing.T) {
	tests := []struct {
		name       string
		path       string
		body       string
		updateErr  error
		wantStatus int
		wantCode   string
	}{
		{
			name:       "bad report id",
			path:       "/api/v1/admin/reports/bad",
			body:       `{"status":"resolved"}`,
			wantStatus: http.StatusBadRequest,
			wantCode:   CodeInvalidRequest,
		},
		{
			name:       "bad status",
			path:       "/api/v1/admin/reports/rpt_01ARZ3NDEKTSV4RRFFQ69G5FAV",
			body:       `{"status":"closed"}`,
			wantStatus: http.StatusBadRequest,
			wantCode:   CodeInvalidRequest,
		},
		{
			name:       "missing status",
			path:       "/api/v1/admin/reports/rpt_01ARZ3NDEKTSV4RRFFQ69G5FAV",
			body:       `{}`,
			wantStatus: http.StatusBadRequest,
			wantCode:   CodeInvalidRequest,
		},
		{
			name:       "not found",
			path:       "/api/v1/admin/reports/rpt_01ARZ3NDEKTSV4RRFFQ69G5FAV",
			body:       `{"status":"resolved"}`,
			updateErr:  store.ErrNotFound,
			wantStatus: http.StatusNotFound,
			wantCode:   CodeNotFound,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			moderation := &fakeAdmin{principal: fullPrincipal(), reportUpdateErr: tt.updateErr}
			app := newAdminApp(t, moderation)
			resp, err := app.Test(adminRequest(http.MethodPatch, tt.path, tt.body, "token"))
			if err != nil {
				t.Fatalf("request: %v", err)
			}
			defer closeResponse(t, resp.Body)
			if resp.StatusCode != tt.wantStatus {
				t.Fatalf("status = %d, want %d", resp.StatusCode, tt.wantStatus)
			}
			if detail := decodeEnvelope(t, resp.Body); detail.Code != tt.wantCode {
				t.Errorf("code = %q, want %q", detail.Code, tt.wantCode)
			}
		})
	}
}
