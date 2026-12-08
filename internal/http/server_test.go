package http

import (
	"context"
	"encoding/json"
	"io"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v3"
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

			var body struct {
				Status string `json:"status"`
			}
			if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
				t.Fatalf("decode: %v", err)
			}
			wantBody := "ready"
			if tt.wantStatus != fiber.StatusOK {
				wantBody = "unavailable"
			}
			if body.Status != wantBody {
				t.Errorf("status = %q, want %q", body.Status, wantBody)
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
		Name       string          `json:"name"`
		APIVersion string          `json:"api_version"`
		Features   map[string]bool `json:"features"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if doc.Name != "Test Flock" {
		t.Errorf("name = %q, want %q", doc.Name, "Test Flock")
	}
	if doc.APIVersion != APIVersion {
		t.Errorf("api_version = %q, want %q", doc.APIVersion, APIVersion)
	}
	if len(doc.Features) == 0 {
		t.Error("features must not be empty")
	}
	for _, feature := range []string{"registration", "health_checks", "search", "reports", "federation"} {
		if _, ok := doc.Features[feature]; !ok {
			t.Errorf("features missing %q", feature)
		}
	}
	if got := resp.Header.Get("Cache-Control"); got != "public, max-age=300" {
		t.Errorf("cache-control = %q", got)
	}
}

func TestNotFoundIsJSON(t *testing.T) {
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
}
