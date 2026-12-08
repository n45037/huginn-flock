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
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v3"

	"github.com/huginn/huginn-flock/internal/registry"
	"github.com/huginn/huginn-flock/internal/store"
)

type fakeRegistry struct {
	challengeResponse *registry.ChallengeResponse
	challengeErr      error
	nest              *store.Nest
	registerErr       error
	updateErr         error
	deleteErr         error
	lastChallenge     registry.ChallengeRequest
	lastAction        registry.SignedAction
	lastPath          string
	retryAfter        time.Duration
}

func (f *fakeRegistry) IssueChallenge(_ context.Context, req registry.ChallengeRequest) (*registry.ChallengeResponse, error) {
	f.lastChallenge = req
	return f.challengeResponse, f.challengeErr
}

func (f *fakeRegistry) Register(_ context.Context, action registry.SignedAction) (*store.Nest, error) {
	f.lastAction = action
	if f.registerErr != nil {
		return nil, f.registerErr
	}
	return f.nest, nil
}

func (f *fakeRegistry) Update(_ context.Context, pathNestID string, action registry.SignedAction) (*store.Nest, error) {
	f.lastPath = pathNestID
	f.lastAction = action
	if f.updateErr != nil {
		return nil, f.updateErr
	}
	return f.nest, nil
}

func (f *fakeRegistry) Delete(_ context.Context, pathNestID string, action registry.SignedAction) error {
	f.lastPath = pathNestID
	f.lastAction = action
	return f.deleteErr
}

func (f *fakeRegistry) RetryAfter() time.Duration {
	if f.retryAfter > 0 {
		return f.retryAfter
	}
	return time.Minute
}

func newRegistryApp(t *testing.T, reg Registry) *fiber.App {
	t.Helper()
	return New(Options{
		Name:         "Test Flock",
		PublicURL:    "http://localhost:8081",
		Version:      "test",
		Registry:     reg,
		ReadyTimeout: time.Second,
	})
}

func jsonRequest(method, path, body string) *http.Request {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	return req
}

func decodeEnvelope(t *testing.T, body io.Reader) errorDetail {
	t.Helper()
	var envelope errorEnvelope
	if err := json.NewDecoder(body).Decode(&envelope); err != nil {
		t.Fatalf("decode error envelope: %v", err)
	}
	return envelope.Error
}

func TestCreateChallengeHTTP(t *testing.T) {
	expires := time.Date(2026, 12, 8, 12, 5, 0, 0, time.UTC)
	reg := &fakeRegistry{challengeResponse: &registry.ChallengeResponse{
		NestID:    "nst_01ARZ3NDEKTSV4RRFFQ69G5FAV",
		Action:    "register",
		URL:       "https://nest.example.test",
		Challenge: "AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8",
		ExpiresAt: expires,
	}}
	app := newRegistryApp(t, reg)

	resp, err := app.Test(jsonRequest(http.MethodPost, "/api/v1/challenges",
		`{"nest_id":"nst_01ARZ3NDEKTSV4RRFFQ69G5FAV","action":"register","url":"https://nest.example.test"}`))
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer closeResponse(t, resp.Body)

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	var body challengeResponse
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.ExpiresAt != "2026-12-08T12:05:00.000Z" {
		t.Errorf("expires_at = %q", body.ExpiresAt)
	}
	if body.Challenge != reg.challengeResponse.Challenge {
		t.Errorf("challenge = %q", body.Challenge)
	}
	if reg.lastChallenge.NestID != "nst_01ARZ3NDEKTSV4RRFFQ69G5FAV" {
		t.Errorf("registry request = %+v", reg.lastChallenge)
	}
	if got := resp.Header.Get("Huginn-Spec-Version"); got != "1.0.0-rc.1" {
		t.Errorf("Huginn-Spec-Version = %q", got)
	}
}

func TestChallengeRequestValidationHTTP(t *testing.T) {
	app := newRegistryApp(t, &fakeRegistry{})

	tests := []struct {
		name       string
		request    *http.Request
		wantStatus int
		wantCode   string
	}{
		{
			name:       "missing content type",
			request:    httptest.NewRequest(http.MethodPost, "/api/v1/challenges", strings.NewReader(`{}`)),
			wantStatus: http.StatusUnsupportedMediaType,
			wantCode:   "unsupported_media_type",
		},
		{
			name: "text content type",
			request: func() *http.Request {
				req := httptest.NewRequest(http.MethodPost, "/api/v1/challenges", strings.NewReader(`{}`))
				req.Header.Set("Content-Type", "text/plain")
				return req
			}(),
			wantStatus: http.StatusUnsupportedMediaType,
			wantCode:   "unsupported_media_type",
		},
		{
			name:       "empty body",
			request:    jsonRequest(http.MethodPost, "/api/v1/challenges", ""),
			wantStatus: http.StatusBadRequest,
			wantCode:   "invalid_request",
		},
		{
			name:       "malformed json",
			request:    jsonRequest(http.MethodPost, "/api/v1/challenges", `{`),
			wantStatus: http.StatusBadRequest,
			wantCode:   "invalid_request",
		},
		{
			name:       "oversize body",
			request:    jsonRequest(http.MethodPost, "/api/v1/challenges", `{"x":"`+strings.Repeat("a", maxJSONBody)+`"}`),
			wantStatus: http.StatusRequestEntityTooLarge,
			wantCode:   "payload_too_large",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp, err := app.Test(tt.request)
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
			if detail.RequestID == "" {
				t.Error("request_id must be set")
			}
		})
	}
}

func fullNest() *store.Nest {
	description := "A test-only nest used in fixtures."
	iconURL := "https://nest.example.test/icon.png"
	return &store.Nest{
		NestID:          "nst_01ARZ3NDEKTSV4RRFFQ69G5FAV",
		URL:             "https://nest.example.test",
		Name:            "Example Nest",
		Description:     &description,
		IconURL:         &iconURL,
		SpecVersion:     "1.0.0-rc.1",
		PublicKey:       "11qYAYKxCrfVS_7TyWQHOg7hcvPapiMlrwIaaPcHURo",
		APIVersions:     []string{"v1"},
		APIBaseURL:      "https://nest.example.test/api/v1",
		GatewayVersions: []string{"1"},
		GatewayURL:      "wss://nest.example.test/gateway/v1",
		Features:        map[string]bool{"media": true, "voice": true, "video": false, "flock_registration": true},
		Limits:          &store.Limits{MessageLength: 4000, AttachmentMB: 25},
		Software:        &store.Software{Name: "huginn-nest", Version: "0.1.0"},
		Tags:            []string{"gaming", "community"},
		Status:          store.StatusListed,
		VerifiedAt:      time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC),
		LastSeenAt:      time.Date(2026, 12, 8, 12, 15, 0, 0, time.UTC),
		CreatedAt:       time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC),
		UpdatedAt:       time.Date(2026, 12, 8, 12, 15, 0, 0, time.UTC),
	}
}

func TestRegisterHTTP(t *testing.T) {
	reg := &fakeRegistry{nest: fullNest()}
	app := newRegistryApp(t, reg)

	resp, err := app.Test(jsonRequest(http.MethodPost, "/api/v1/nests",
		`{"nest_id":"nst_01ARZ3NDEKTSV4RRFFQ69G5FAV","action":"register","url":"https://nest.example.test","public_key":"11qYAYKxCrfVS_7TyWQHOg7hcvPapiMlrwIaaPcHURo","challenge":"AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8","timestamp":"2026-12-08T12:00:00.000Z","signature":"AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8gISIjJCUmJygpKissLS4vMDEyMzQ1Njc4OTo7PD0-Pw"}`))
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer closeResponse(t, resp.Body)

	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("status = %d, want 201", resp.StatusCode)
	}
	var body listingResponse
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	want := listingFromStore(reg.nest)
	if !reflect.DeepEqual(body, want) {
		t.Errorf("listing = %+v, want %+v", body, want)
	}
	if reg.lastAction.Action != "register" || reg.lastAction.NestID != reg.nest.NestID {
		t.Errorf("registry action = %+v", reg.lastAction)
	}
}

func TestRegistryErrorMapping(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
	}{
		{name: "invalid request", err: &registry.Error{Kind: registry.KindInvalidRequest, Field: "url", Message: "bad url"}, wantStatus: http.StatusBadRequest, wantCode: "invalid_request"},
		{name: "invalid signature", err: &registry.Error{Kind: registry.KindInvalidSignature}, wantStatus: http.StatusUnauthorized, wantCode: "invalid_signature"},
		{name: "challenge expired", err: &registry.Error{Kind: registry.KindChallengeExpired}, wantStatus: http.StatusUnauthorized, wantCode: "challenge_expired"},
		{name: "not found", err: &registry.Error{Kind: registry.KindNotFound}, wantStatus: http.StatusNotFound, wantCode: "not_found"},
		{name: "conflict", err: &registry.Error{Kind: registry.KindConflict}, wantStatus: http.StatusConflict, wantCode: "conflict"},
		{name: "verification failed", err: &registry.Error{Kind: registry.KindVerificationFailed, Reason: "identity_mismatch", URL: "https://nest.example.test"}, wantStatus: http.StatusUnprocessableEntity, wantCode: "verification_failed"},
		{name: "rate limited", err: &registry.Error{Kind: registry.KindRateLimited}, wantStatus: http.StatusTooManyRequests, wantCode: "rate_limited"},
		{name: "internal", err: &registry.Error{Kind: registry.KindInternal, Err: errors.New("database unavailable")}, wantStatus: http.StatusInternalServerError, wantCode: "internal"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reg := &fakeRegistry{registerErr: tt.err}
			app := newRegistryApp(t, reg)
			resp, err := app.Test(jsonRequest(http.MethodPost, "/api/v1/nests", `{}`))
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
			if tt.wantCode == "verification_failed" {
				if detail.Details["reason"] != "identity_mismatch" {
					t.Errorf("details = %+v", detail.Details)
				}
			}
			if tt.wantCode == "rate_limited" {
				if resp.Header.Get("Retry-After") == "" {
					t.Error("Retry-After header is missing")
				}
				if detail.Details["retry_after"] == nil {
					t.Errorf("details = %+v", detail.Details)
				}
			}
		})
	}
}

func TestUpdateHTTP(t *testing.T) {
	reg := &fakeRegistry{nest: fullNest()}
	app := newRegistryApp(t, reg)
	req := jsonRequest(http.MethodPut, "/api/v1/nests/nst_01ARZ3NDEKTSV4RRFFQ69G5FAV",
		`{"nest_id":"nst_01ARZ3NDEKTSV4RRFFQ69G5FAV","action":"update","url":"https://nest.example.test"}`)
	resp, err := app.Test(req)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer closeResponse(t, resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if reg.lastPath != "nst_01ARZ3NDEKTSV4RRFFQ69G5FAV" {
		t.Errorf("path = %q", reg.lastPath)
	}
	if reg.lastAction.Action != "update" {
		t.Errorf("action = %+v", reg.lastAction)
	}
}

func TestDeleteHTTP(t *testing.T) {
	reg := &fakeRegistry{}
	app := newRegistryApp(t, reg)
	req := jsonRequest(http.MethodDelete, "/api/v1/nests/nst_01ARZ3NDEKTSV4RRFFQ69G5FAV",
		`{"nest_id":"nst_01ARZ3NDEKTSV4RRFFQ69G5FAV","action":"delete","url":"https://nest.example.test"}`)
	resp, err := app.Test(req)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer closeResponse(t, resp.Body)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", resp.StatusCode)
	}
	if reg.lastPath != "nst_01ARZ3NDEKTSV4RRFFQ69G5FAV" || reg.lastAction.Action != "delete" {
		t.Errorf("delete call = %q %+v", reg.lastPath, reg.lastAction)
	}
}

func TestRegistryUnavailable(t *testing.T) {
	app := newRegistryApp(t, nil)
	resp, err := app.Test(jsonRequest(http.MethodPost, "/api/v1/challenges", `{}`))
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer closeResponse(t, resp.Body)
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", resp.StatusCode)
	}
	detail := decodeEnvelope(t, resp.Body)
	if detail.Code != "unavailable" {
		t.Errorf("code = %q", detail.Code)
	}
}

func TestMethodNotAllowed(t *testing.T) {
	app := newRegistryApp(t, &fakeRegistry{})
	resp, err := app.Test(httptest.NewRequest(http.MethodGet, "/api/v1/challenges", nil))
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer closeResponse(t, resp.Body)
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want 405", resp.StatusCode)
	}
	detail := decodeEnvelope(t, resp.Body)
	if detail.Code != "method_not_allowed" {
		t.Errorf("code = %q", detail.Code)
	}
}

func TestListingMatchesGoldenFixture(t *testing.T) {
	raw, err := os.ReadFile("../../spec/fixtures/golden/flock/listing.json")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	var want map[string]any
	if err := json.Unmarshal(raw, &want); err != nil {
		t.Fatalf("decode fixture: %v", err)
	}

	encoded, err := json.Marshal(listingFromStore(fullNest()))
	if err != nil {
		t.Fatalf("marshal listing: %v", err)
	}
	var got map[string]any
	if err := json.Unmarshal(encoded, &got); err != nil {
		t.Fatalf("decode listing: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("listing JSON does not match the golden fixture:\n got: %s\nwant: %s", encoded, raw)
	}
}
