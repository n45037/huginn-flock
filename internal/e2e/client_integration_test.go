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

// Package e2e exercises the client-facing flock flow against PostgreSQL and a
// fake nest. It uses the real HTTP app, registry, search, and SSRF-safe
// verifier; only the nest and the database are test fixtures.
package e2e

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"testing"
	"time"

	"github.com/gofiber/fiber/v3"

	flockhttp "github.com/huginn/huginn-flock/internal/http"
	"github.com/huginn/huginn-flock/internal/registry"
	"github.com/huginn/huginn-flock/internal/search"
	"github.com/huginn/huginn-flock/internal/store"
	"github.com/huginn/huginn-flock/internal/verify"
)

const (
	e2eNestID = "nst_01ARZ3NDEKTSV4RRFFQ69G5FAV"
	e2eName   = "Integration Test Nest"
)

type challengeResponse struct {
	NestID    string `json:"nest_id"`
	Action    string `json:"action"`
	URL       string `json:"url"`
	Challenge string `json:"challenge"`
	ExpiresAt string `json:"expires_at"`
}

type signedActionRequest struct {
	NestID    string `json:"nest_id"`
	Action    string `json:"action"`
	URL       string `json:"url"`
	PublicKey string `json:"public_key"`
	Challenge string `json:"challenge"`
	Timestamp string `json:"timestamp"`
	Signature string `json:"signature"`
}

type listingResponse struct {
	NestID      string   `json:"nest_id"`
	URL         string   `json:"url"`
	Name        string   `json:"name"`
	Tags        []string `json:"tags"`
	PublicKey   string   `json:"public_key"`
	Status      string   `json:"status"`
	SpecVersion string   `json:"spec_version"`
	API         struct {
		Versions []string `json:"versions"`
		BaseURL  string   `json:"base_url"`
	} `json:"api"`
}

type listingPageResponse struct {
	Items []listingResponse `json:"items"`
	Page  struct {
		Next    *string `json:"next"`
		Prev    *string `json:"prev"`
		HasMore bool    `json:"has_more"`
	} `json:"page"`
}

type errorEnvelope struct {
	Error struct {
		Code string `json:"code"`
	} `json:"error"`
}

func TestClientFlowRegisterSearchFetch(t *testing.T) {
	st, pool := newTestStore(t)
	ctx := context.Background()

	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	publicKeyString := base64.RawURLEncoding.EncodeToString(publicKey)

	mux := http.NewServeMux()
	nestServer := httptest.NewServer(mux)
	t.Cleanup(nestServer.Close)
	mux.HandleFunc("/.well-known/huginn", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		document := map[string]any{
			"spec_version": "1.0.0-rc.1",
			"nest": map[string]any{
				"id":          e2eNestID,
				"name":        e2eName,
				"description": "A test-only nest used by the client flow.",
				"public_url":  nestServer.URL,
			},
			"public_key": publicKeyString,
			"tags":       []string{"community", "e2e"},
			"software": map[string]string{
				"name":    "huginn-nest",
				"version": "0.1.0",
			},
			"api": map[string]any{
				"versions": []string{"v1"},
				"base_url": nestServer.URL + "/api/v1",
			},
			"gateway": map[string]any{
				"versions": []string{"1"},
				"url":      "wss://nest.example.test/gateway/v1",
			},
			"features": map[string]bool{
				"flock_registration": true,
				"media":              true,
			},
			"limits": map[string]int{
				"message_length": 4000,
				"attachment_mb":  25,
			},
		}
		if err := json.NewEncoder(w).Encode(document); err != nil {
			t.Errorf("encode well-known: %v", err)
		}
	})

	verifier := verify.New(verify.Options{
		AllowLoopbackHTTP:      true,
		AllowLoopbackAddresses: true,
	})
	registryService := registry.New(registry.Options{
		Store:             st,
		Verifier:          verifier,
		AllowLoopbackHTTP: true,
	})
	searchService := search.New(search.Options{Store: st})
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	app := flockhttp.New(flockhttp.Options{
		Name:                "E2E Flock",
		PublicURL:           "https://flock.example.test",
		Version:             "test",
		Logger:              logger,
		Store:               st,
		Registry:            registryService,
		Search:              searchService,
		HealthCheckInterval: 5 * time.Minute,
		ReadyTimeout:        time.Second,
	})

	challenge := issueChallenge(t, app, nestServer.URL)
	timestamp := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	signature := ed25519.Sign(privateKey, registry.CanonicalBytes(
		"register", e2eNestID, nestServer.URL, challenge.Challenge, timestamp,
	))
	action := signedActionRequest{
		NestID:    e2eNestID,
		Action:    "register",
		URL:       nestServer.URL,
		PublicKey: publicKeyString,
		Challenge: challenge.Challenge,
		Timestamp: timestamp,
		Signature: base64.RawURLEncoding.EncodeToString(signature),
	}

	resp, body := doRequest(t, app, http.MethodPost, "/api/v1/nests", action)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("register status = %d, want 201: %s", resp.StatusCode, body)
	}
	var registered listingResponse
	decodeJSON(t, body, &registered)
	if registered.NestID != e2eNestID || registered.URL != nestServer.URL {
		t.Errorf("registered listing = %+v", registered)
	}
	if registered.Name != e2eName || registered.Status != store.StatusListed {
		t.Errorf("registered name/status = %q/%q", registered.Name, registered.Status)
	}
	if registered.PublicKey != publicKeyString || registered.SpecVersion != "1.0.0-rc.1" {
		t.Errorf("registered identity = %+v", registered)
	}
	if !slices.Contains(registered.Tags, "community") || !slices.Contains(registered.Tags, "e2e") {
		t.Errorf("registered tags = %v", registered.Tags)
	}
	if !slices.Equal(registered.API.Versions, []string{"v1"}) {
		t.Errorf("registered api.versions = %v", registered.API.Versions)
	}

	query := url.Values{}
	query.Set("q", "integration")
	query.Add("tag", "community")
	query.Add("feature", "media")
	query.Set("api_version", "v1")
	query.Set("sort", "name")
	query.Set("limit", "10")

	resp, body = doRequest(t, app, http.MethodGet, "/api/v1/nests?"+query.Encode(), nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("search status = %d, want 200: %s", resp.StatusCode, body)
	}
	var page listingPageResponse
	decodeJSON(t, body, &page)
	if len(page.Items) != 1 {
		t.Fatalf("search items = %d, want 1: %s", len(page.Items), body)
	}
	if page.Items[0].NestID != e2eNestID || page.Items[0].URL != nestServer.URL {
		t.Errorf("search item = %+v", page.Items[0])
	}
	if page.Page.HasMore || page.Page.Next != nil || page.Page.Prev != nil {
		t.Errorf("search page = %+v", page.Page)
	}

	resp, body = doRequest(t, app, http.MethodGet, "/api/v1/nests/"+e2eNestID, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("detail status = %d, want 200: %s", resp.StatusCode, body)
	}
	var fetched listingResponse
	decodeJSON(t, body, &fetched)
	if fetched.NestID != e2eNestID || fetched.URL != nestServer.URL || fetched.Name != e2eName {
		t.Errorf("fetched listing = %+v", fetched)
	}

	// An unknown ID must return the same 404 as a delisted one.
	resp, body = doRequest(t, app, http.MethodGet, "/api/v1/nests/nst_01ARZ3NDEKTSV4RRFFQ69G5FAW", nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown detail status = %d, want 404: %s", resp.StatusCode, body)
	}
	var unknownEnvelope errorEnvelope
	decodeJSON(t, body, &unknownEnvelope)
	if unknownEnvelope.Error.Code != "not_found" {
		t.Errorf("unknown detail code = %q, want not_found", unknownEnvelope.Error.Code)
	}

	// A delisted record must disappear from both public paths without
	// revealing whether it exists.
	if _, err := pool.Exec(ctx,
		"UPDATE nests SET status = $2, updated_at = now() WHERE nest_id = $1",
		e2eNestID, store.StatusDelisted,
	); err != nil {
		t.Fatalf("delist: %v", err)
	}

	resp, body = doRequest(t, app, http.MethodGet, "/api/v1/nests/"+e2eNestID, nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("delisted detail status = %d, want 404: %s", resp.StatusCode, body)
	}
	var envelope errorEnvelope
	decodeJSON(t, body, &envelope)
	if envelope.Error.Code != "not_found" {
		t.Errorf("delisted detail code = %q, want not_found", envelope.Error.Code)
	}

	resp, body = doRequest(t, app, http.MethodGet, "/api/v1/nests?"+query.Encode(), nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("delisted search status = %d, want 200: %s", resp.StatusCode, body)
	}
	decodeJSON(t, body, &page)
	if len(page.Items) != 0 {
		t.Errorf("delisted search items = %d, want 0", len(page.Items))
	}
}

func issueChallenge(t *testing.T, app *fiber.App, nestURL string) challengeResponse {
	t.Helper()
	request := map[string]string{
		"nest_id": e2eNestID,
		"action":  "register",
		"url":     nestURL,
	}
	resp, body := doRequest(t, app, http.MethodPost, "/api/v1/challenges", request)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("challenge status = %d, want 200: %s", resp.StatusCode, body)
	}
	var challenge challengeResponse
	decodeJSON(t, body, &challenge)
	if challenge.NestID != e2eNestID || challenge.Action != "register" || challenge.URL != nestURL {
		t.Fatalf("challenge binding = %+v", challenge)
	}
	if challenge.Challenge == "" {
		t.Fatal("challenge is empty")
	}
	return challenge
}

func doRequest(t *testing.T, app *fiber.App, method, path string, body any) (*http.Response, []byte) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("encode request body: %v", err)
		}
		reader = bytes.NewReader(raw)
	}
	request := httptest.NewRequest(method, path, reader)
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	resp, err := app.Test(request, fiber.TestConfig{Timeout: 10 * time.Second})
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read %s %s response: %v", method, path, err)
	}
	if err := resp.Body.Close(); err != nil {
		t.Fatalf("close %s %s response: %v", method, path, err)
	}
	return resp, raw
}

func decodeJSON(t *testing.T, raw []byte, dst any) {
	t.Helper()
	if err := json.Unmarshal(raw, dst); err != nil {
		t.Fatalf("decode response: %v: %s", err, raw)
	}
}
