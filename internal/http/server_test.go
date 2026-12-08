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
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v3"

	"github.com/huginn/huginn-flock/internal/metrics"
	"github.com/huginn/huginn-flock/internal/search"
	"github.com/huginn/huginn-flock/internal/store"
)

type pingerFunc func(context.Context) error

func (f pingerFunc) Ping(ctx context.Context) error { return f(ctx) }

func closeResponse(t *testing.T, body io.Closer) {
	t.Helper()
	if err := body.Close(); err != nil {
		t.Errorf("close response body: %v", err)
	}
}

func newTestApp(t *testing.T, store Pinger) *fiber.App {
	t.Helper()
	return New(Options{
		Name:         "Test Flock",
		Store:        store,
		ReadyTimeout: time.Second,
	})
}

func TestHealthz(t *testing.T) {
	app := newTestApp(t, pingerFunc(func(context.Context) error { return context.DeadlineExceeded }))

	resp, err := app.Test(httptest.NewRequest("GET", "/healthz", nil))
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer closeResponse(t, resp.Body)

	if resp.StatusCode != fiber.StatusOK {
		t.Fatalf("status = %d, want %d", resp.StatusCode, fiber.StatusOK)
	}
	if got := resp.Header.Get("X-Request-ID"); got == "" {
		t.Error("X-Request-ID header is empty")
	}
	if got := resp.Header.Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", got)
	}
	if got := resp.Header.Get("Set-Cookie"); got != "" {
		t.Errorf("Set-Cookie = %q, want none", got)
	}
	if got := resp.Header.Get("Huginn-Spec-Version"); got != "1.0.0-rc.1" {
		t.Errorf("Huginn-Spec-Version = %q", got)
	}

	var body struct {
		Status string `json:"status"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.Status != "ok" {
		t.Errorf("status = %q, want ok", body.Status)
	}
}

func TestRequestIDIsReused(t *testing.T) {
	app := newTestApp(t, nil)

	req := httptest.NewRequest("GET", "/healthz", nil)
	req.Header.Set("X-Request-ID", "test-request-id")
	resp, err := app.Test(req)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer closeResponse(t, resp.Body)

	if got := resp.Header.Get("X-Request-ID"); got != "test-request-id" {
		t.Errorf("X-Request-ID = %q, want test-request-id", got)
	}
}

func TestReadyz(t *testing.T) {
	tests := []struct {
		name       string
		store      Pinger
		wantStatus int
	}{
		{
			name:       "database reachable",
			store:      pingerFunc(func(context.Context) error { return nil }),
			wantStatus: fiber.StatusOK,
		},
		{
			name:       "database unreachable",
			store:      pingerFunc(func(context.Context) error { return context.DeadlineExceeded }),
			wantStatus: fiber.StatusServiceUnavailable,
		},
		{
			name:       "no store configured",
			store:      nil,
			wantStatus: fiber.StatusServiceUnavailable,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			app := newTestApp(t, tt.store)
			resp, err := app.Test(httptest.NewRequest("GET", "/readyz", nil))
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
			if got := resp.Header.Get("Set-Cookie"); got != "" {
				t.Errorf("Set-Cookie = %q, want none", got)
			}

			if tt.wantStatus == fiber.StatusOK {
				var body struct {
					Status string `json:"status"`
				}
				if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
					t.Fatalf("decode: %v", err)
				}
				if body.Status != "ready" {
					t.Errorf("status = %q, want ready", body.Status)
				}
				return
			}

			detail := decodeEnvelope(t, resp.Body)
			if detail.Code != "unavailable" {
				t.Errorf("code = %q, want unavailable", detail.Code)
			}
		})
	}
}

func TestReadyzHonorsTimeout(t *testing.T) {
	app := New(Options{
		Name: "Test Flock",
		Store: pingerFunc(func(ctx context.Context) error {
			<-ctx.Done()
			return ctx.Err()
		}),
		ReadyTimeout: 20 * time.Millisecond,
	})

	resp, err := app.Test(httptest.NewRequest("GET", "/readyz", nil))
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer closeResponse(t, resp.Body)

	if resp.StatusCode != fiber.StatusServiceUnavailable {
		t.Fatalf("status = %d, want %d", resp.StatusCode, fiber.StatusServiceUnavailable)
	}
}

func TestWellKnown(t *testing.T) {
	app := newTestApp(t, nil)

	resp, err := app.Test(httptest.NewRequest("GET", "/.well-known/huginn-flock.json", nil))
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer closeResponse(t, resp.Body)

	if resp.StatusCode != fiber.StatusOK {
		t.Fatalf("status = %d, want %d", resp.StatusCode, fiber.StatusOK)
	}

	var doc struct {
		SpecVersion string `json:"spec_version"`
		Flock       struct {
			Name        string  `json:"name"`
			Description *string `json:"description"`
			PublicURL   string  `json:"public_url"`
			Software    struct {
				Name    string `json:"name"`
				Version string `json:"version"`
			} `json:"software"`
		} `json:"flock"`
		API struct {
			Versions []string `json:"versions"`
			BaseURL  string   `json:"base_url"`
		} `json:"api"`
		Features map[string]bool `json:"features"`
		Limits   struct {
			MaxTags               int `json:"max_tags"`
			HealthCheckIntervalMS int `json:"health_check_interval_ms"`
			ReportMaxLength       int `json:"report_max_length"`
		} `json:"limits"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if doc.SpecVersion != "1.0.0-rc.1" {
		t.Errorf("spec_version = %q, want 1.0.0-rc.1", doc.SpecVersion)
	}
	if doc.Flock.Name != "Test Flock" {
		t.Errorf("flock.name = %q, want %q", doc.Flock.Name, "Test Flock")
	}
	if doc.Flock.PublicURL != "http://localhost:8081" {
		t.Errorf("flock.public_url = %q", doc.Flock.PublicURL)
	}
	if doc.Flock.Software.Name != "huginn-flock" {
		t.Errorf("software.name = %q", doc.Flock.Software.Name)
	}
	if len(doc.API.Versions) != 1 || doc.API.Versions[0] != APIVersion {
		t.Errorf("api.versions = %v", doc.API.Versions)
	}
	if doc.API.BaseURL != "http://localhost:8081/api/v1" {
		t.Errorf("api.base_url = %q", doc.API.BaseURL)
	}
	if len(doc.Features) == 0 {
		t.Error("features must not be empty")
	}
	if doc.Features["reports"] != true || doc.Features["federation"] != false {
		t.Errorf("features = %v, want reports true and federation false", doc.Features)
	}
	if doc.Limits.MaxTags != 10 || doc.Limits.HealthCheckIntervalMS != 300000 {
		t.Errorf("limits = %+v", doc.Limits)
	}
	if got := resp.Header.Get("Cache-Control"); got != "public, max-age=300" {
		t.Errorf("cache-control = %q", got)
	}
	if got := resp.Header.Get("Huginn-Spec-Version"); got != "1.0.0-rc.1" {
		t.Errorf("Huginn-Spec-Version = %q", got)
	}
}

func TestNotFoundUsesSharedEnvelope(t *testing.T) {
	app := newTestApp(t, nil)

	resp, err := app.Test(httptest.NewRequest("GET", "/does-not-exist", nil))
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer closeResponse(t, resp.Body)

	if resp.StatusCode != fiber.StatusNotFound {
		t.Fatalf("status = %d, want %d", resp.StatusCode, fiber.StatusNotFound)
	}
	if got := resp.Header.Get("Content-Type"); !strings.HasPrefix(got, "application/json") {
		t.Errorf("content-type = %q, want application/json", got)
	}
	if got := resp.Header.Get("Huginn-Spec-Version"); got != "1.0.0-rc.1" {
		t.Errorf("Huginn-Spec-Version = %q", got)
	}

	var body struct {
		Error struct {
			Code      string         `json:"code"`
			Message   string         `json:"message"`
			Details   map[string]any `json:"details"`
			RequestID string         `json:"request_id"`
		} `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.Error.Code != "not_found" {
		t.Errorf("code = %q, want not_found", body.Error.Code)
	}
	if body.Error.Message == "" {
		t.Error("message must not be empty")
	}
	if body.Error.RequestID == "" || body.Error.RequestID != resp.Header.Get("X-Request-ID") {
		t.Errorf("request_id = %q, header = %q", body.Error.RequestID, resp.Header.Get("X-Request-ID"))
	}
}

func TestPublicDiscoverySurface(t *testing.T) {
	searcher := &fakeSearch{
		page: search.Page{Items: []store.Nest{*fullNest()}},
		nest: fullNest(),
	}
	app := newSearchApp(t, searcher)

	paths := []string{
		"/.well-known/huginn-flock.json",
		"/api/v1/nests",
		"/api/v1/nests/" + fullNest().NestID,
	}
	for _, path := range paths {
		t.Run(path, func(t *testing.T) {
			resp, err := app.Test(getRequest(t, path))
			if err != nil {
				t.Fatalf("request: %v", err)
			}
			defer closeResponse(t, resp.Body)

			if resp.StatusCode != fiber.StatusOK {
				t.Fatalf("status = %d, want 200", resp.StatusCode)
			}
			if got := resp.Header.Get("Content-Type"); !strings.HasPrefix(got, "application/json") {
				t.Errorf("Content-Type = %q, want application/json", got)
			}
			if got := resp.Header.Get("Huginn-Spec-Version"); got != "1.0.0-rc.1" {
				t.Errorf("Huginn-Spec-Version = %q", got)
			}
			if got := resp.Header.Get("X-Request-ID"); got == "" {
				t.Error("X-Request-ID is empty")
			}
			if got := resp.Header.Get("Set-Cookie"); got != "" {
				t.Errorf("Set-Cookie = %q, want none", got)
			}
			if got := resp.Header.Get("Access-Control-Allow-Origin"); got != "" {
				t.Errorf("Access-Control-Allow-Origin = %q, CORS must stay disabled", got)
			}

			wantCache := ""
			if path == "/.well-known/huginn-flock.json" {
				wantCache = "public, max-age=300"
			}
			if got := resp.Header.Get("Cache-Control"); got != wantCache {
				t.Errorf("Cache-Control = %q, want %q", got, wantCache)
			}
		})
	}
}

func TestRequestMetrics(t *testing.T) {
	collector := metrics.New("test")
	app := New(Options{
		Name:         "Test Flock",
		Store:        pingerFunc(func(context.Context) error { return nil }),
		Metrics:      collector,
		ReadyTimeout: time.Second,
	})

	for _, path := range []string{"/healthz", "/does-not-exist"} {
		resp, err := app.Test(httptest.NewRequest("GET", path, nil))
		if err != nil {
			t.Fatalf("request %s: %v", path, err)
		}
		closeResponse(t, resp.Body)
	}

	recorder := httptest.NewRecorder()
	collector.Handler().ServeHTTP(recorder, httptest.NewRequest("GET", "/metrics", nil))
	body := recorder.Body.String()
	for _, want := range []string{
		`flock_http_requests_total{method="GET",route="/healthz",status="200"} 1`,
		`flock_http_requests_total{method="GET",route="unmatched",status="404"} 1`,
		`flock_http_in_flight_requests 0`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("metrics body is missing %q\n%s", want, body)
		}
	}
}

func TestSecurityHeaders(t *testing.T) {
	app := newTestApp(t, nil)
	for _, path := range []string{"/healthz", "/.well-known/huginn-flock.json", "/does-not-exist"} {
		resp, err := app.Test(httptest.NewRequest("GET", path, nil))
		if err != nil {
			t.Fatalf("request %s: %v", path, err)
		}
		closeResponse(t, resp.Body)
		if got := resp.Header.Get("X-Content-Type-Options"); got != "nosniff" {
			t.Errorf("%s X-Content-Type-Options = %q", path, got)
		}
		if got := resp.Header.Get("X-Frame-Options"); got != "DENY" {
			t.Errorf("%s X-Frame-Options = %q", path, got)
		}
		if got := resp.Header.Get("Referrer-Policy"); got != "no-referrer" {
			t.Errorf("%s Referrer-Policy = %q", path, got)
		}
		if got := resp.Header.Get("Content-Security-Policy"); got == "" {
			t.Errorf("%s Content-Security-Policy is empty", path)
		}
	}
}

func TestTrustedProxyIP(t *testing.T) {
	client := &http.Client{
		Timeout:   5 * time.Second,
		Transport: &http.Transport{Proxy: nil},
	}
	start := func(t *testing.T, trust bool, proxies []string) string {
		t.Helper()
		app := New(Options{
			Name:           "Test Flock",
			TrustProxy:     trust,
			TrustedProxies: proxies,
		})
		app.Get("/ip", func(c fiber.Ctx) error { return c.SendString(c.IP()) })
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatalf("listen: %v", err)
		}
		done := make(chan struct{})
		go func() {
			defer close(done)
			_ = app.Listener(ln)
		}()
		t.Cleanup(func() {
			_ = app.Shutdown()
			<-done
		})
		return "http://" + ln.Addr().String()
	}

	tests := []struct {
		name      string
		trust     bool
		proxies   []string
		forwarded string
		want      string
	}{
		{
			name:      "trusted proxy uses forwarded address",
			trust:     true,
			proxies:   []string{"127.0.0.1"},
			forwarded: "203.0.113.9",
			want:      "203.0.113.9",
		},
		{
			name:      "untrusted peer cannot spoof forwarded address",
			trust:     true,
			proxies:   []string{"192.0.2.1"},
			forwarded: "203.0.113.9",
			want:      "127.0.0.1",
		},
		{
			name:      "trust disabled ignores forwarded address",
			trust:     false,
			forwarded: "203.0.113.9",
			want:      "127.0.0.1",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			request, err := http.NewRequest(http.MethodGet, start(t, tt.trust, tt.proxies)+"/ip", nil)
			if err != nil {
				t.Fatalf("build request: %v", err)
			}
			request.Header.Set("X-Forwarded-For", tt.forwarded)
			resp, err := client.Do(request)
			if err != nil {
				t.Fatalf("request: %v", err)
			}
			defer closeResponse(t, resp.Body)
			body, err := io.ReadAll(resp.Body)
			if err != nil {
				t.Fatalf("read body: %v", err)
			}
			if got := string(body); got != tt.want {
				t.Errorf("c.IP() = %q, want %q", got, tt.want)
			}
		})
	}
}
