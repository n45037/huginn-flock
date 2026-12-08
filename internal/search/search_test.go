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

package search

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/huginn/huginn-flock/internal/store"
)

type fakeStore struct {
	rows      []store.SearchRow
	searchErr error
	queries   []store.SearchQuery

	nest   *store.Nest
	getErr error
	getID  string
}

func (f *fakeStore) SearchNests(_ context.Context, query store.SearchQuery) ([]store.SearchRow, error) {
	f.queries = append(f.queries, query)
	return f.rows, f.searchErr
}

func (f *fakeStore) GetPublicNest(_ context.Context, nestID string) (*store.Nest, error) {
	f.getID = nestID
	return f.nest, f.getErr
}

func sampleRows(now time.Time) []store.SearchRow {
	return []store.SearchRow{
		{
			Nest:     store.Nest{NestID: "nst_01ARZ3NDEKTSV4RRFFQ69G5FAV", Name: "Alpha", LastSeenAt: now.Add(3 * time.Minute), CreatedAt: now.Add(1 * time.Minute)},
			NameKey:  "alpha",
			SortTime: now.Add(3 * time.Minute),
		},
		{
			Nest:     store.Nest{NestID: "nst_01ARZ3NDEKTSV4RRFFQ69G5FAW", Name: "Beta", LastSeenAt: now.Add(2 * time.Minute), CreatedAt: now.Add(2 * time.Minute)},
			NameKey:  "beta",
			SortTime: now.Add(2 * time.Minute),
		},
		{
			Nest:     store.Nest{NestID: "nst_01ARZ3NDEKTSV4RRFFQ69G5FAX", Name: "Gamma", LastSeenAt: now.Add(1 * time.Minute), CreatedAt: now.Add(3 * time.Minute)},
			NameKey:  "gamma",
			SortTime: now.Add(1 * time.Minute),
		},
	}
}

func newTestService(t *testing.T, fake *fakeStore, now time.Time) *Service {
	t.Helper()
	return New(Options{
		Store:     fake,
		Now:       func() time.Time { return now },
		CursorTTL: time.Hour,
	})
}

func TestSearchDefaultsAndEmptyPage(t *testing.T) {
	fake := &fakeStore{}
	svc := newTestService(t, fake, time.Now())

	page, err := svc.Search(context.Background(), Params{})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if page.Items == nil {
		t.Error("items must not be nil")
	}
	if len(page.Items) != 0 || page.Next != "" || page.HasMore {
		t.Errorf("page = %+v", page)
	}
	if len(fake.queries) != 1 {
		t.Fatalf("queries = %d", len(fake.queries))
	}
	query := fake.queries[0]
	if query.Sort != store.SearchSortName || query.Limit != DefaultLimit || query.After != nil {
		t.Errorf("store query = %+v", query)
	}
}

func TestSearchNormalizesRepeatableFilters(t *testing.T) {
	fake := &fakeStore{}
	svc := newTestService(t, fake, time.Now())

	_, err := svc.Search(context.Background(), Params{
		Query:      "  gaming  ",
		Tags:       []string{"zeta", "alpha", "alpha"},
		Features:   []string{"voice", "media", "media"},
		APIVersion: "v1",
		Sort:       SortLastSeen,
		Limit:      10,
	})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	query := fake.queries[0]
	if query.Text != "gaming" {
		t.Errorf("text = %q", query.Text)
	}
	if !slices.Equal(query.Tags, []string{"alpha", "zeta"}) {
		t.Errorf("tags = %v", query.Tags)
	}
	if !slices.Equal(query.Features, []string{"media", "voice"}) {
		t.Errorf("features = %v", query.Features)
	}
	if query.Sort != store.SearchSortLastSeen || query.Limit != 10 {
		t.Errorf("query = %+v", query)
	}
}

func TestSearchPageProbeAndCursorRoundTrip(t *testing.T) {
	for _, sort := range []Sort{SortName, SortLastSeen, SortCreated} {
		t.Run(string(sort), func(t *testing.T) {
			now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
			fake := &fakeStore{rows: sampleRows(now)}
			svc := newTestService(t, fake, now)

			first, err := svc.Search(context.Background(), Params{Sort: sort, Limit: 2})
			if err != nil {
				t.Fatalf("Search: %v", err)
			}
			if len(first.Items) != 2 {
				t.Fatalf("items = %d, want 2", len(first.Items))
			}
			if !first.HasMore || first.Next == "" {
				t.Fatalf("page = %+v", first)
			}
			if len(first.Next) > MaxCursorSize {
				t.Errorf("cursor length = %d", len(first.Next))
			}

			last := sampleRows(now)[1]
			fake.rows = sampleRows(now)[2:]
			_, err = svc.Search(context.Background(), Params{Sort: sort, Limit: 2, Cursor: first.Next})
			if err != nil {
				t.Fatalf("Search with cursor: %v", err)
			}
			query := fake.queries[len(fake.queries)-1]
			if query.After == nil {
				t.Fatal("after key is nil")
			}
			if query.After.NestID != last.Nest.NestID {
				t.Errorf("after nest_id = %q, want %q", query.After.NestID, last.Nest.NestID)
			}
			switch sort {
			case SortName:
				if query.After.Name != last.NameKey {
					t.Errorf("after name = %q, want %q", query.After.Name, last.NameKey)
				}
			case SortLastSeen, SortCreated:
				if !query.After.Time.Equal(last.SortTime) {
					t.Errorf("after time = %v, want %v", query.After.Time, last.SortTime)
				}
			}
		})
	}
}

func TestSearchCursorIsFilterBound(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	base := Params{Query: "gaming", Tags: []string{"community"}, Sort: SortName, Limit: 2}

	newCursor := func(t *testing.T) string {
		t.Helper()
		fake := &fakeStore{rows: sampleRows(now)}
		svc := newTestService(t, fake, now)
		page, err := svc.Search(context.Background(), base)
		if err != nil {
			t.Fatalf("Search: %v", err)
		}
		if page.Next == "" {
			t.Fatal("cursor is empty")
		}
		return page.Next
	}

	cursor := newCursor(t)

	tests := []struct {
		name   string
		params Params
	}{
		{name: "different query", params: Params{Query: "books", Tags: []string{"community"}, Sort: SortName, Limit: 2, Cursor: cursor}},
		{name: "different tags", params: Params{Query: "gaming", Tags: []string{"gaming"}, Sort: SortName, Limit: 2, Cursor: cursor}},
		{name: "different sort", params: Params{Query: "gaming", Tags: []string{"community"}, Sort: SortLastSeen, Limit: 2, Cursor: cursor}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := &fakeStore{rows: sampleRows(now)}
			svc := newTestService(t, fake, now)
			_, err := svc.Search(context.Background(), tt.params)
			if !errors.Is(err, ErrInvalidCursor) {
				t.Fatalf("error = %v, want ErrInvalidCursor", err)
			}
			if len(fake.queries) != 0 {
				t.Error("store must not be queried for an invalid cursor")
			}
		})
	}

	t.Run("different limit is allowed", func(t *testing.T) {
		fake := &fakeStore{rows: sampleRows(now)[2:]}
		svc := newTestService(t, fake, now)
		_, err := svc.Search(context.Background(), Params{
			Query: "gaming", Tags: []string{"community"}, Sort: SortName, Limit: 3, Cursor: cursor,
		})
		if err != nil {
			t.Fatalf("Search: %v", err)
		}
	})
}

func TestSearchCursorExpiryAndMalformedValues(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	svc := newTestService(t, &fakeStore{rows: sampleRows(now)}, now)

	page, err := svc.Search(context.Background(), Params{Limit: 2})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	cursor := page.Next

	t.Run("expired", func(t *testing.T) {
		activated := now.Add(2 * time.Hour)
		expired := New(Options{
			Store:     &fakeStore{rows: sampleRows(now)},
			Now:       func() time.Time { return activated },
			CursorTTL: time.Hour,
		})
		if _, err := expired.Search(context.Background(), Params{Limit: 2, Cursor: cursor}); !errors.Is(err, ErrInvalidCursor) {
			t.Errorf("error = %v, want ErrInvalidCursor", err)
		}
	})

	bad := []string{
		"not-base64!",
		"e30", // {}
		strings.Repeat("a", MaxCursorSize+1),
	}
	for _, value := range bad {
		t.Run("malformed", func(t *testing.T) {
			if _, err := svc.Search(context.Background(), Params{Limit: 2, Cursor: value}); !errors.Is(err, ErrInvalidCursor) {
				t.Errorf("cursor %q error = %v, want ErrInvalidCursor", value, err)
			}
		})
	}
}

func TestSearchRejectsInvalidParams(t *testing.T) {
	svc := newTestService(t, &fakeStore{}, time.Now())

	tests := []struct {
		name   string
		params Params
	}{
		{name: "unknown sort", params: Params{Sort: "relevance"}},
		{name: "negative limit", params: Params{Limit: -1}},
		{name: "limit too high", params: Params{Limit: MaxLimit + 1}},
		{name: "query too long", params: Params{Query: strings.Repeat("a", MaxQueryLength+1)}},
		{name: "query with NUL", params: Params{Query: "a\x00b"}},
		{name: "query is not UTF-8", params: Params{Query: "\xff"}},
		{name: "too many tags", params: Params{Tags: []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k"}}},
		{name: "uppercase tag", params: Params{Tags: []string{"Gaming"}}},
		{name: "bad feature", params: Params{Features: []string{"Media"}}},
		{name: "bad api version", params: Params{APIVersion: "1"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := svc.Search(context.Background(), tt.params); !errors.Is(err, ErrInvalidParams) {
				t.Errorf("error = %v, want ErrInvalidParams", err)
			}
		})
	}
}

func TestSearchPropagatesStoreErrors(t *testing.T) {
	fake := &fakeStore{searchErr: errors.New("database unavailable")}
	svc := newTestService(t, fake, time.Now())

	if _, err := svc.Search(context.Background(), Params{}); err == nil {
		t.Fatal("expected an error")
	}
}

func TestGetDelegatesToStore(t *testing.T) {
	want := &store.Nest{NestID: "nst_01ARZ3NDEKTSV4RRFFQ69G5FAV", Name: "Alpha"}
	fake := &fakeStore{nest: want}
	svc := newTestService(t, fake, time.Now())

	got, err := svc.Get(context.Background(), want.NestID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got != want || fake.getID != want.NestID {
		t.Errorf("got = %+v, id = %q", got, fake.getID)
	}

	fake.getErr = store.ErrNotFound
	if _, err := svc.Get(context.Background(), want.NestID); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("error = %v, want ErrNotFound", err)
	}
}
