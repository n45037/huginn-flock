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
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/huginn/huginn-flock/internal/ratelimit"
	"github.com/huginn/huginn-flock/internal/registry"
)

func TestAdminRateLimited(t *testing.T) {
	app := New(Options{
		Name:       "Test Flock",
		Admin:      &fakeAdmin{principal: fullPrincipal()},
		RateLimits: RateLimits{Admin: ratelimit.New(1, time.Minute)},
	})

	first, err := app.Test(adminRequest(http.MethodGet, "/api/v1/admin/nests", "", ""))
	if err != nil {
		t.Fatalf("first request: %v", err)
	}
	defer closeResponse(t, first.Body)
	if first.StatusCode != http.StatusUnauthorized {
		t.Fatalf("first status = %d, want 401", first.StatusCode)
	}

	second, err := app.Test(adminRequest(http.MethodGet, "/api/v1/admin/nests", "", ""))
	if err != nil {
		t.Fatalf("second request: %v", err)
	}
	defer closeResponse(t, second.Body)
	if second.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("second status = %d, want 429", second.StatusCode)
	}
	if got := second.Header.Get("Retry-After"); got != "60" {
		t.Errorf("Retry-After = %q, want 60", got)
	}
	if got := second.Header.Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", got)
	}
	detail := decodeEnvelope(t, second.Body)
	if detail.Code != CodeRateLimited {
		t.Errorf("code = %q, want rate_limited", detail.Code)
	}
	if retry, ok := detail.Details["retry_after"].(float64); !ok || int(retry) != 60 {
		t.Errorf("details.retry_after = %v", detail.Details["retry_after"])
	}
}

func TestReportRateLimitedPerSource(t *testing.T) {
	app := New(Options{
		Name:       "Test Flock",
		Admin:      &fakeAdmin{report: goldenReport()},
		RateLimits: RateLimits{Reports: ratelimit.New(1, time.Minute)},
	})

	first, err := app.Test(jsonRequest(http.MethodPost,
		"/api/v1/nests/"+testNestID+"/reports", `{"reason":"spam"}`))
	if err != nil {
		t.Fatalf("first request: %v", err)
	}
	defer closeResponse(t, first.Body)
	if first.StatusCode != http.StatusCreated {
		t.Fatalf("first status = %d, want 201", first.StatusCode)
	}

	second, err := app.Test(jsonRequest(http.MethodPost,
		"/api/v1/nests/"+testNestID+"/reports", `{"reason":"spam"}`))
	if err != nil {
		t.Fatalf("second request: %v", err)
	}
	defer closeResponse(t, second.Body)
	if second.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("second status = %d, want 429", second.StatusCode)
	}
	if got := second.Header.Get("Retry-After"); got != "60" {
		t.Errorf("Retry-After = %q, want 60", got)
	}
	if detail := decodeEnvelope(t, second.Body); detail.Code != CodeRateLimited {
		t.Errorf("code = %q", detail.Code)
	}
}

func TestReportRateLimitedPerListing(t *testing.T) {
	app := New(Options{
		Name:       "Test Flock",
		Admin:      &fakeAdmin{report: goldenReport()},
		RateLimits: RateLimits{ReportPerListing: ratelimit.New(1, time.Minute)},
	})
	otherNest := "nst_01ARZ3NDEKTSV4RRFFQ69G5FAW"

	first, err := app.Test(jsonRequest(http.MethodPost,
		"/api/v1/nests/"+testNestID+"/reports", `{"reason":"spam"}`))
	if err != nil {
		t.Fatalf("first request: %v", err)
	}
	defer closeResponse(t, first.Body)
	if first.StatusCode != http.StatusCreated {
		t.Fatalf("first status = %d, want 201", first.StatusCode)
	}

	second, err := app.Test(jsonRequest(http.MethodPost,
		"/api/v1/nests/"+testNestID+"/reports", `{"reason":"spam"}`))
	if err != nil {
		t.Fatalf("second request: %v", err)
	}
	defer closeResponse(t, second.Body)
	if second.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("second status = %d, want 429", second.StatusCode)
	}

	other, err := app.Test(jsonRequest(http.MethodPost,
		"/api/v1/nests/"+otherNest+"/reports", `{"reason":"spam"}`))
	if err != nil {
		t.Fatalf("other request: %v", err)
	}
	defer closeResponse(t, other.Body)
	if other.StatusCode != http.StatusCreated {
		t.Fatalf("other listing status = %d, want 201", other.StatusCode)
	}
}

func TestSearchRateLimited(t *testing.T) {
	app := New(Options{
		Name:       "Test Flock",
		Search:     &fakeSearch{},
		RateLimits: RateLimits{Search: ratelimit.New(1, time.Minute)},
	})

	first, err := app.Test(adminRequest(http.MethodGet, "/api/v1/nests", "", ""))
	if err != nil {
		t.Fatalf("first request: %v", err)
	}
	defer closeResponse(t, first.Body)
	if first.StatusCode != http.StatusOK {
		t.Fatalf("first status = %d, want 200", first.StatusCode)
	}
	if got := first.Header.Get("X-RateLimit-Limit"); got != "1" {
		t.Errorf("X-RateLimit-Limit = %q, want 1", got)
	}
	if got := first.Header.Get("X-RateLimit-Remaining"); got != "0" {
		t.Errorf("X-RateLimit-Remaining = %q, want 0", got)
	}
	if reset := first.Header.Get("X-RateLimit-Reset"); reset == "" {
		t.Error("X-RateLimit-Reset is empty")
	} else if _, err := strconv.ParseInt(reset, 10, 64); err != nil {
		t.Errorf("X-RateLimit-Reset = %q: %v", reset, err)
	}

	second, err := app.Test(adminRequest(http.MethodGet, "/api/v1/nests", "", ""))
	if err != nil {
		t.Fatalf("second request: %v", err)
	}
	defer closeResponse(t, second.Body)
	if second.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("second status = %d, want 429", second.StatusCode)
	}
	if got := second.Header.Get("X-RateLimit-Remaining"); got != "0" {
		t.Errorf("second X-RateLimit-Remaining = %q, want 0", got)
	}
	if got := second.Header.Get("Retry-After"); got == "" {
		t.Error("second Retry-After is empty")
	}
}

func TestRegistrationRateLimited(t *testing.T) {
	app := New(Options{
		Name: "Test Flock",
		Registry: &fakeRegistry{challengeResponse: &registry.ChallengeResponse{
			NestID:    testNestID,
			Action:    "register",
			URL:       "https://nest.example.test",
			Challenge: "AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8",
			ExpiresAt: time.Now().Add(time.Minute),
		}},
		RateLimits: RateLimits{Registration: ratelimit.New(1, time.Minute)},
	})

	first, err := app.Test(jsonRequest(http.MethodPost, "/api/v1/challenges", `{}`))
	if err != nil {
		t.Fatalf("first request: %v", err)
	}
	defer closeResponse(t, first.Body)
	if first.StatusCode != http.StatusOK {
		t.Fatalf("first status = %d, want 200", first.StatusCode)
	}

	second, err := app.Test(jsonRequest(http.MethodPost, "/api/v1/challenges", `{}`))
	if err != nil {
		t.Fatalf("second request: %v", err)
	}
	defer closeResponse(t, second.Body)
	if second.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("second status = %d, want 429", second.StatusCode)
	}
}
