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
	"net/url"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v3"

	"github.com/huginn/huginn-flock/internal/search"
	"github.com/huginn/huginn-flock/internal/store"
)

type fakeSearch struct {
	page      search.Page
	searchErr error
	nest      *store.Nest
	getErr    error
	params    []search.Params
	getIDs    []string
}

func (f *fakeSearch) Search(_ context.Context, params search.Params) (search.Page, error) {
	f.params = append(f.params, params)
	return f.page, f.searchErr
}

func (f *fakeSearch) Get(_ context.Context, nestID string) (*store.Nest, error) {
	f.getIDs = append(f.getIDs, nestID)
	return f.nest, f.getErr
}

func newSearchApp(t *testing.T, searcher Search) *fiber.App {
	t.Helper()
	return New(Options{
		Name:         "Test Flock",
		PublicURL:    "http://localhost:8081",
		Version:      "test",
		Search:       searcher,
		ReadyTimeout: time.Second,
	})
}

func getRequest(t *testing.T, path string) *http.Request {
	t.Helper()
	return httptest.NewRequest(http.MethodGet, path, nil)
}

func decodeMap(t *testing.T, body io.Reader) map[string]any {
	t.Helper()
	var value map[string]any
	if err := json.NewDecoder(body).Decode(&value); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	return value
}

func readGoldenMap(t *testing.T, path string) map[string]any {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	var value map[string]any
	if err := json.Unmarshal(raw, &value); err != nil {
		t.Fatalf("decode fixture: %v", err)
	}
	return value
}

func TestListNestsMatchesGoldenFixture(t *testing.T) {
	searcher := &fakeSearch{page: search.Page{Items: []store.Nest{*fullNest()}}}
	app := newSearchApp(t, searcher)

	resp, err := app.Test(getRequest(t, "/api/v1/nests"))
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer closeResponse(t, resp.Body)

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	got := decodeMap(t, resp.Body)
	want := readGoldenMap(t, "../../spec/fixtures/golden/flock/listing-list-response.json")
	if !reflect.DeepEqual(got, want) {
		t.Errorf("list response does not match the golden fixture:\n got: %v\nwant: %v", got, want)
	}
}

func TestListNestsParsesEveryFilter(t *testing.T) {
	searcher := &fakeSearch{}
	app := newSearchApp(t, searcher)

	query := url.Values{}
	query.Set("q", "  gaming  ")
	query.Add("tag", "community")
	query.Add("tag", "gaming")
	query.Add("feature", "media")
	query.Add("feature", "voice")
	query.Set("api_version", "v1")
	query.Set("sort", "last_seen")
	query.Set("limit", "7")
	query.Set("cursor", "opaque-cursor")
	path := "/api/v1/nests?" + query.Encode()

	resp, err := app.Test(getRequest(t, path))
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer closeResponse(t, resp.Body)

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if len(searcher.params) != 1 {
		t.Fatalf("search calls = %d", len(searcher.params))
	}
	params := searcher.params[0]
	if params.Query != "gaming" {
		t.Errorf("query = %q", params.Query)
	}
	if !reflect.DeepEqual(params.Tags, []string{"community", "gaming"}) {
		t.Errorf("tags = %v", params.Tags)
	}
	if !reflect.DeepEqual(params.Features, []string{"media", "voice"}) {
		t.Errorf("features = %v", params.Features)
	}
	if params.APIVersion != "v1" || params.Sort != search.SortLastSeen || params.Limit != 7 {
		t.Errorf("params = %+v", params)
	}
	if params.Cursor != "opaque-cursor" {
		t.Errorf("cursor = %q", params.Cursor)
	}
}

func TestListNestsEmptyPage(t *testing.T) {
	searcher := &fakeSearch{page: search.Page{Items: []store.Nest{}}}
	app := newSearchApp(t, searcher)

	resp, err := app.Test(getRequest(t, "/api/v1/nests"))
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer closeResponse(t, resp.Body)

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	if !strings.Contains(string(body), `"items":[]`) {
		t.Errorf("empty items is not an array: %s", body)
	}

	var decoded struct {
		Items []any `json:"items"`
		Page  struct {
			Next    *string `json:"next"`
			Prev    *string `json:"prev"`
			HasMore bool    `json:"has_more"`
		} `json:"page"`
	}
	if err := json.Unmarshal(body, &decoded); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if decoded.Items == nil || len(decoded.Items) != 0 {
		t.Errorf("items = %v", decoded.Items)
	}
	if decoded.Page.Next != nil || decoded.Page.Prev != nil || decoded.Page.HasMore {
		t.Errorf("page = %+v", decoded.Page)
	}
}

func TestListNestsPageCursor(t *testing.T) {
	next := "next-cursor"
	searcher := &fakeSearch{page: search.Page{
		Items:   []store.Nest{*fullNest()},
		Next:    next,
		HasMore: true,
	}}
	app := newSearchApp(t, searcher)

	resp, err := app.Test(getRequest(t, "/api/v1/nests"))
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer closeResponse(t, resp.Body)

	var body struct {
		Page struct {
			Next    *string `json:"next"`
			Prev    *string `json:"prev"`
			HasMore bool    `json:"has_more"`
		} `json:"page"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.Page.Next == nil || *body.Page.Next != next {
		t.Errorf("next = %v", body.Page.Next)
	}
	if body.Page.Prev != nil {
		t.Errorf("prev = %v, want null", body.Page.Prev)
	}
	if !body.Page.HasMore {
		t.Error("has_more = false")
	}
}

func TestListNestsParameterValidation(t *testing.T) {
	tests := []struct {
		name      string
		query     string
		wantCode  string
		wantField string
	}{
		{name: "empty q", query: "q=", wantCode: "invalid_request", wantField: "q"},
		{name: "long q", query: "q=" + strings.Repeat("a", search.MaxQueryLength+1), wantCode: "invalid_request", wantField: "q"},
		{name: "duplicate q", query: "q=a&q=b", wantCode: "invalid_request", wantField: "q"},
		{name: "empty tag", query: "tag=", wantCode: "invalid_request", wantField: "tag"},
		{name: "uppercase tag", query: "tag=Gaming", wantCode: "invalid_request", wantField: "tag"},
		{name: "duplicate tag", query: "tag=gaming&tag=gaming", wantCode: "invalid_request", wantField: "tag"},
		{name: "too many tags", query: repeatQuery("tag", 11), wantCode: "invalid_request", wantField: "tag"},
		{name: "bad feature", query: "feature=Media", wantCode: "invalid_request", wantField: "feature"},
		{name: "duplicate feature", query: "feature=media&feature=media", wantCode: "invalid_request", wantField: "feature"},
		{name: "too many features", query: repeatQuery("feature", 33), wantCode: "invalid_request", wantField: "feature"},
		{name: "bad api version", query: "api_version=1", wantCode: "invalid_request", wantField: "api_version"},
		{name: "unknown sort", query: "sort=relevance", wantCode: "invalid_request", wantField: "sort"},
		{name: "empty sort", query: "sort=", wantCode: "invalid_request", wantField: "sort"},
		{name: "zero limit", query: "limit=0", wantCode: "invalid_request", wantField: "limit"},
		{name: "large limit", query: "limit=101", wantCode: "invalid_request", wantField: "limit"},
		{name: "non numeric limit", query: "limit=many", wantCode: "invalid_request", wantField: "limit"},
		{name: "duplicate limit", query: "limit=1&limit=2", wantCode: "invalid_request", wantField: "limit"},
		{name: "empty cursor", query: "cursor=", wantCode: "invalid_cursor", wantField: ""},
		{name: "oversize cursor", query: "cursor=" + strings.Repeat("a", search.MaxCursorSize+1), wantCode: "invalid_cursor", wantField: ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			searcher := &fakeSearch{}
			app := newSearchApp(t, searcher)
			resp, err := app.Test(getRequest(t, "/api/v1/nests?"+tt.query))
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
			if tt.wantField != "" && detail.Details["field"] != tt.wantField {
				t.Errorf("field = %v, want %q", detail.Details["field"], tt.wantField)
			}
			if len(searcher.params) != 0 {
				t.Error("search must not be called for invalid parameters")
			}
		})
	}
}

func repeatQuery(key string, count int) string {
	values := make(url.Values)
	for i := 0; i < count; i++ {
		values.Add(key, "value"+string(rune('a'+i%26)))
	}
	return values.Encode()
}

func TestListNestsErrorMapping(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
	}{
		{name: "invalid cursor", err: search.ErrInvalidCursor, wantStatus: http.StatusBadRequest, wantCode: "invalid_cursor"},
		{name: "invalid params", err: search.ErrInvalidParams, wantStatus: http.StatusBadRequest, wantCode: "invalid_request"},
		{name: "internal", err: errors.New("database unavailable"), wantStatus: http.StatusInternalServerError, wantCode: "internal"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			app := newSearchApp(t, &fakeSearch{searchErr: tt.err})
			resp, err := app.Test(getRequest(t, "/api/v1/nests"))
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

func TestGetNestMatchesGoldenFixture(t *testing.T) {
	searcher := &fakeSearch{nest: fullNest()}
	app := newSearchApp(t, searcher)

	resp, err := app.Test(getRequest(t, "/api/v1/nests/"+fullNest().NestID))
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer closeResponse(t, resp.Body)

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	got := decodeMap(t, resp.Body)
	want := readGoldenMap(t, "../../spec/fixtures/golden/flock/listing.json")
	if !reflect.DeepEqual(got, want) {
		t.Errorf("detail does not match the golden fixture:\n got: %v\nwant: %v", got, want)
	}
	if len(searcher.getIDs) != 1 || searcher.getIDs[0] != fullNest().NestID {
		t.Errorf("get ids = %v", searcher.getIDs)
	}
}

func TestGetNestErrors(t *testing.T) {
	t.Run("unknown or delisted", func(t *testing.T) {
		app := newSearchApp(t, &fakeSearch{getErr: store.ErrNotFound})
		resp, err := app.Test(getRequest(t, "/api/v1/nests/nst_01ARZ3NDEKTSV4RRFFQ69G5FAV"))
		if err != nil {
			t.Fatalf("request: %v", err)
		}
		defer closeResponse(t, resp.Body)
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("status = %d, want 404", resp.StatusCode)
		}
		if detail := decodeEnvelope(t, resp.Body); detail.Code != "not_found" {
			t.Errorf("code = %q", detail.Code)
		}
	})

	t.Run("malformed id", func(t *testing.T) {
		searcher := &fakeSearch{}
		app := newSearchApp(t, searcher)
		resp, err := app.Test(getRequest(t, "/api/v1/nests/not-a-nest"))
		if err != nil {
			t.Fatalf("request: %v", err)
		}
		defer closeResponse(t, resp.Body)
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400", resp.StatusCode)
		}
		detail := decodeEnvelope(t, resp.Body)
		if detail.Code != "invalid_request" || detail.Details["field"] != "nest_id" {
			t.Errorf("detail = %+v", detail)
		}
		if len(searcher.getIDs) != 0 {
			t.Error("search must not be called for a malformed id")
		}
	})

	t.Run("internal", func(t *testing.T) {
		app := newSearchApp(t, &fakeSearch{getErr: errors.New("database unavailable")})
		resp, err := app.Test(getRequest(t, "/api/v1/nests/nst_01ARZ3NDEKTSV4RRFFQ69G5FAV"))
		if err != nil {
			t.Fatalf("request: %v", err)
		}
		defer closeResponse(t, resp.Body)
		if resp.StatusCode != http.StatusInternalServerError {
			t.Fatalf("status = %d, want 500", resp.StatusCode)
		}
		if detail := decodeEnvelope(t, resp.Body); detail.Code != "internal" {
			t.Errorf("code = %q", detail.Code)
		}
	})
}

func TestSearchUnavailable(t *testing.T) {
	app := newSearchApp(t, nil)

	for _, path := range []string{
		"/api/v1/nests",
		"/api/v1/nests/nst_01ARZ3NDEKTSV4RRFFQ69G5FAV",
	} {
		resp, err := app.Test(getRequest(t, path))
		if err != nil {
			t.Fatalf("request: %v", err)
		}
		if resp.StatusCode != http.StatusServiceUnavailable {
			t.Fatalf("%s status = %d, want 503", path, resp.StatusCode)
		}
		detail := decodeEnvelope(t, resp.Body)
		if detail.Code != "unavailable" {
			t.Errorf("%s code = %q", path, detail.Code)
		}
		closeResponse(t, resp.Body)
	}
}
