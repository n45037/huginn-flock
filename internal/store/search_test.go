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

package store

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
)

const searchPublicKey = "11qYAYKxCrfVS_7TyWQHOg7hcvPapiMlrwIaaPcHURo"

type searchFixtureNest struct {
	id          string
	slug        string
	name        string
	description *string
	tags        []string
	features    map[string]bool
	apiVersions []string
	status      string
	lastSeen    time.Time
	created     time.Time
}

func stringPtr(value string) *string { return &value }

func insertSearchFixtures(t *testing.T, st *Store, base time.Time) []searchFixtureNest {
	t.Helper()
	fixtures := []searchFixtureNest{
		{
			id:          "nst_01ARZ3NDEKTSV4RRFFQ69G5FAV",
			slug:        "alpha",
			name:        "Alpha Gaming",
			description: stringPtr("A cozy gaming community"),
			tags:        []string{"gaming", "community"},
			features:    map[string]bool{"media": true, "voice": true},
			apiVersions: []string{"v1"},
			status:      StatusListed,
			lastSeen:    base.Add(3 * time.Minute),
			created:     base.Add(1 * time.Minute),
		},
		{
			id:          "nst_01ARZ3NDEKTSV4RRFFQ69G5FAW",
			slug:        "beta",
			name:        "beta books",
			description: stringPtr("Readers and writers"),
			tags:        []string{"books"},
			features:    map[string]bool{"media": true, "voice": false},
			apiVersions: []string{"v2"},
			status:      StatusUnreachable,
			lastSeen:    base.Add(1 * time.Minute),
			created:     base.Add(2 * time.Minute),
		},
		{
			id:          "nst_01ARZ3NDEKTSV4RRFFQ69G5FAX",
			slug:        "gamma",
			name:        "Gamma Gaming",
			description: stringPtr("Competitive play"),
			tags:        []string{"gaming"},
			features:    map[string]bool{"media": true, "voice": true},
			apiVersions: []string{"v1", "v2"},
			status:      StatusListed,
			lastSeen:    base.Add(2 * time.Minute),
			created:     base.Add(3 * time.Minute),
		},
		{
			id:          "nst_01ARZ3NDEKTSV4RRFFQ69G5FAY",
			slug:        "example",
			name:        "Example Nest",
			description: stringPtr("A test-only nest used in fixtures."),
			tags:        []string{"community"},
			features:    map[string]bool{"media": true},
			apiVersions: []string{"v1"},
			status:      StatusListed,
			lastSeen:    base.Add(4 * time.Minute),
			created:     base.Add(4 * time.Minute),
		},
		{
			id:          "nst_01ARZ3NDEKTSV4RRFFQ69G5FAZ",
			slug:        "hidden",
			name:        "Hidden Gaming",
			description: stringPtr("Secret gaming community"),
			tags:        []string{"gaming", "community"},
			features:    map[string]bool{"media": true, "voice": true},
			apiVersions: []string{"v1"},
			status:      StatusDelisted,
			lastSeen:    base.Add(5 * time.Minute),
			created:     base.Add(5 * time.Minute),
		},
	}

	ctx := context.Background()
	for _, fixture := range fixtures {
		nest := &Nest{
			NestID:          fixture.id,
			URL:             "https://" + fixture.slug + ".example.test",
			Name:            fixture.name,
			Description:     fixture.description,
			SpecVersion:     "1.0.0-rc.1",
			PublicKey:       searchPublicKey,
			APIVersions:     fixture.apiVersions,
			APIBaseURL:      "https://" + fixture.slug + ".example.test/api/v1",
			GatewayVersions: []string{"1"},
			GatewayURL:      "wss://" + fixture.slug + ".example.test/gateway/v1",
			Features:        fixture.features,
			Tags:            fixture.tags,
			Status:          fixture.status,
			VerifiedAt:      fixture.lastSeen,
			LastSeenAt:      fixture.lastSeen,
			CreatedAt:       fixture.created,
			UpdatedAt:       fixture.lastSeen,
		}
		if err := st.CreateNest(ctx, nest); err != nil {
			t.Fatalf("CreateNest %s: %v", fixture.slug, err)
		}
	}
	return fixtures
}

func searchIDs(rows []SearchRow) []string {
	ids := make([]string, len(rows))
	for i, row := range rows {
		ids[i] = row.Nest.NestID
	}
	return ids
}

func TestSearchNestsFiltersAndVisibility(t *testing.T) {
	st := newTestStore(t)
	base := time.Now().UTC().Truncate(time.Millisecond)
	insertSearchFixtures(t, st, base)
	ctx := context.Background()

	tests := []struct {
		name  string
		query SearchQuery
		want  []string
	}{
		{
			name:  "name full text case insensitive",
			query: SearchQuery{Text: "GAMING"},
			want: []string{
				"nst_01ARZ3NDEKTSV4RRFFQ69G5FAV",
				"nst_01ARZ3NDEKTSV4RRFFQ69G5FAX",
			},
		},
		{
			name:  "description full text",
			query: SearchQuery{Text: "readers"},
			want:  []string{"nst_01ARZ3NDEKTSV4RRFFQ69G5FAW"},
		},
		{
			name:  "trigram substring",
			query: SearchQuery{Text: "xampl"},
			want:  []string{"nst_01ARZ3NDEKTSV4RRFFQ69G5FAY"},
		},
		{
			name:  "every tag must match",
			query: SearchQuery{Tags: []string{"gaming", "community"}},
			want:  []string{"nst_01ARZ3NDEKTSV4RRFFQ69G5FAV"},
		},
		{
			name:  "every feature must be true",
			query: SearchQuery{Features: []string{"media", "voice"}},
			want: []string{
				"nst_01ARZ3NDEKTSV4RRFFQ69G5FAV",
				"nst_01ARZ3NDEKTSV4RRFFQ69G5FAX",
			},
		},
		{
			name:  "false feature does not match",
			query: SearchQuery{Features: []string{"voice"}},
			want: []string{
				"nst_01ARZ3NDEKTSV4RRFFQ69G5FAV",
				"nst_01ARZ3NDEKTSV4RRFFQ69G5FAX",
			},
		},
		{
			name:  "api version",
			query: SearchQuery{APIVersion: "v2"},
			want: []string{
				"nst_01ARZ3NDEKTSV4RRFFQ69G5FAW",
				"nst_01ARZ3NDEKTSV4RRFFQ69G5FAX",
			},
		},
		{
			name:  "filters combine with AND",
			query: SearchQuery{Text: "gaming", Tags: []string{"community"}, APIVersion: "v1"},
			want:  []string{"nst_01ARZ3NDEKTSV4RRFFQ69G5FAV"},
		},
		{
			name:  "delisted is never visible",
			query: SearchQuery{Text: "secret"},
			want:  []string{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.query.Sort = SearchSortName
			tt.query.Limit = 50
			rows, err := st.SearchNests(ctx, tt.query)
			if err != nil {
				t.Fatalf("SearchNests: %v", err)
			}
			if got := searchIDs(rows); !slices.Equal(got, tt.want) {
				t.Errorf("ids = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestSearchNestsOrderingAndKeysetWalk(t *testing.T) {
	st := newTestStore(t)
	base := time.Now().UTC().Truncate(time.Millisecond)
	insertSearchFixtures(t, st, base)
	ctx := context.Background()

	// Expected public order per sort. nest_id ascending breaks ties.
	orders := map[string][]string{
		SearchSortName: {
			"nst_01ARZ3NDEKTSV4RRFFQ69G5FAV", // Alpha Gaming
			"nst_01ARZ3NDEKTSV4RRFFQ69G5FAW", // beta books
			"nst_01ARZ3NDEKTSV4RRFFQ69G5FAY", // Example Nest
			"nst_01ARZ3NDEKTSV4RRFFQ69G5FAX", // Gamma Gaming
		},
		SearchSortLastSeen: {
			"nst_01ARZ3NDEKTSV4RRFFQ69G5FAY", // base+4m
			"nst_01ARZ3NDEKTSV4RRFFQ69G5FAV", // base+3m
			"nst_01ARZ3NDEKTSV4RRFFQ69G5FAX", // base+2m
			"nst_01ARZ3NDEKTSV4RRFFQ69G5FAW", // base+1m
		},
		SearchSortCreated: {
			"nst_01ARZ3NDEKTSV4RRFFQ69G5FAY", // base+4m
			"nst_01ARZ3NDEKTSV4RRFFQ69G5FAX", // base+3m
			"nst_01ARZ3NDEKTSV4RRFFQ69G5FAW", // base+2m
			"nst_01ARZ3NDEKTSV4RRFFQ69G5FAV", // base+1m
		},
	}

	for sort, want := range orders {
		t.Run(sort, func(t *testing.T) {
			const pageSize = 2
			var got []string
			var after *SearchKey

			for pages := 0; ; pages++ {
				if pages > 10 {
					t.Fatal("keyset walk did not terminate")
				}
				rows, err := st.SearchNests(ctx, SearchQuery{
					Sort:  sort,
					Limit: pageSize,
					After: after,
				})
				if err != nil {
					t.Fatalf("SearchNests: %v", err)
				}
				page := rows
				if len(page) > pageSize {
					page = page[:pageSize]
				}
				got = append(got, searchIDs(page)...)
				if len(rows) <= pageSize {
					break
				}
				last := page[len(page)-1]
				after = &SearchKey{
					Name:   last.NameKey,
					Time:   last.SortTime,
					NestID: last.Nest.NestID,
				}
			}

			if !slices.Equal(got, want) {
				t.Errorf("ids = %v, want %v", got, want)
			}
			if duplicates := duplicateIDs(got); len(duplicates) > 0 {
				t.Errorf("duplicate ids in walk: %v", duplicates)
			}
		})
	}
}

func duplicateIDs(ids []string) []string {
	seen := make(map[string]bool, len(ids))
	var duplicates []string
	for _, id := range ids {
		if seen[id] {
			duplicates = append(duplicates, id)
			continue
		}
		seen[id] = true
	}
	return duplicates
}

func TestSearchNestsProbesOneExtraRow(t *testing.T) {
	st := newTestStore(t)
	base := time.Now().UTC().Truncate(time.Millisecond)
	insertSearchFixtures(t, st, base)

	rows, err := st.SearchNests(context.Background(), SearchQuery{
		Sort:  SearchSortName,
		Limit: 2,
	})
	if err != nil {
		t.Fatalf("SearchNests: %v", err)
	}
	if len(rows) != 3 {
		t.Fatalf("rows = %d, want 3 (limit + 1)", len(rows))
	}
}

func TestSearchNestsRejectsInvalidInput(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()

	if _, err := st.SearchNests(ctx, SearchQuery{Limit: 0}); err == nil {
		t.Error("zero limit must fail")
	}
	if _, err := st.SearchNests(ctx, SearchQuery{Limit: 1, Sort: "relevance"}); err == nil {
		t.Error("unknown sort must fail")
	}
}

func TestSearchNestsSQLInjectionIsLiteral(t *testing.T) {
	st := newTestStore(t)
	base := time.Now().UTC().Truncate(time.Millisecond)
	insertSearchFixtures(t, st, base)
	ctx := context.Background()

	queries := []SearchQuery{
		{Text: "' OR 1=1 --"},
		{Text: "%"},
		{Text: "_"},
		{Text: `\`},
		{Tags: []string{"gaming' OR '1'='1"}},
		{Features: []string{`media" OR "1`}},
		{APIVersion: "v1' OR '1'='1"},
	}
	for _, query := range queries {
		query.Sort = SearchSortName
		query.Limit = 50
		rows, err := st.SearchNests(ctx, query)
		if err != nil {
			t.Fatalf("SearchNests(%+v): %v", query, err)
		}
		if len(rows) != 0 {
			t.Errorf("SearchNests(%+v) returned %d rows, want 0", query, len(rows))
		}
	}

	// A percent sign in a real name still matches literally.
	if err := st.CreateNest(ctx, &Nest{
		NestID:          "nst_01ARZ3NDEKTSV4RRFFQ69G5FB0",
		URL:             "https://percent.example.test",
		Name:            "100% Community",
		SpecVersion:     "1.0.0-rc.1",
		PublicKey:       searchPublicKey,
		APIVersions:     []string{"v1"},
		APIBaseURL:      "https://percent.example.test/api/v1",
		GatewayVersions: []string{"1"},
		GatewayURL:      "wss://percent.example.test/gateway/v1",
		Features:        map[string]bool{},
		Status:          StatusListed,
		VerifiedAt:      base,
		LastSeenAt:      base,
		CreatedAt:       base,
		UpdatedAt:       base,
	}); err != nil {
		t.Fatalf("CreateNest: %v", err)
	}
	rows, err := st.SearchNests(ctx, SearchQuery{Text: "%", Sort: SearchSortName, Limit: 50})
	if err != nil {
		t.Fatalf("SearchNests: %v", err)
	}
	if got := searchIDs(rows); !slices.Equal(got, []string{"nst_01ARZ3NDEKTSV4RRFFQ69G5FB0"}) {
		t.Errorf("ids = %v, want only the literal percent name", got)
	}
}

func TestGetPublicNestVisibility(t *testing.T) {
	st := newTestStore(t)
	base := time.Now().UTC().Truncate(time.Millisecond)
	insertSearchFixtures(t, st, base)
	ctx := context.Background()

	for _, tt := range []struct {
		name string
		id   string
	}{
		{name: "listed", id: "nst_01ARZ3NDEKTSV4RRFFQ69G5FAV"},
		{name: "unreachable", id: "nst_01ARZ3NDEKTSV4RRFFQ69G5FAW"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			nest, err := st.GetPublicNest(ctx, tt.id)
			if err != nil {
				t.Fatalf("GetPublicNest: %v", err)
			}
			if nest.NestID != tt.id {
				t.Errorf("nest_id = %q", nest.NestID)
			}
			if len(nest.Tags) == 0 {
				t.Error("tags were not hydrated")
			}
		})
	}

	for _, tt := range []struct {
		name string
		id   string
	}{
		{name: "delisted", id: "nst_01ARZ3NDEKTSV4RRFFQ69G5FAZ"},
		{name: "unknown", id: "nst_01ARZ3NDEKTSV4RRFFQ69G5FB1"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := st.GetPublicNest(ctx, tt.id); !errors.Is(err, ErrNotFound) {
				t.Errorf("error = %v, want ErrNotFound", err)
			}
		})
	}
}
