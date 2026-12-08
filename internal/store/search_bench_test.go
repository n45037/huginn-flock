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
	"os"
	"testing"
)

const benchmarkNests = 500

func BenchmarkSearch(b *testing.B) {
	if os.Getenv("TEST_DATABASE_URL") == "" {
		b.Skip("TEST_DATABASE_URL is not set")
	}
	pool := newTestPool(b)
	migrateTestDatabase(b, pool)
	if _, err := pool.Exec(context.Background(), `
		INSERT INTO nests (
			nest_id, url, name, description, spec_version, public_key,
			api_versions, api_base_url, gateway_versions, gateway_url,
			features, limits, software, status, verified_at, last_seen_at,
			created_at, updated_at, next_check_at, consecutive_failures, last_error
		)
		SELECT
			'nst_' || lpad(i::text, 26, '0'),
			'nest-' || i || '.example.test',
			'Nest ' || i || ' Gaming',
			'Benchmark listing ' || i || ' for search.',
			'1.0.0-rc.1',
			'11qYAYKxCrfVS_7TyWQHOg7hcvPapiMlrwIaaPcHURo',
			ARRAY['v1'],
			'nest-' || i || '.example.test/api/v1',
			ARRAY['1'],
			'wss://nest-' || i || '.example.test/gateway/v1',
			'{"media": true, "voice": true}'::jsonb,
			NULL,
			'{"name": "huginn-nest", "version": "0.1.0"}'::jsonb,
			'listed',
			now() - (i || ' minutes')::interval,
			now() - (i || ' minutes')::interval,
			now() - (i || ' days')::interval,
			now() - (i || ' minutes')::interval,
			now() + interval '1 day',
			0,
			NULL
		FROM generate_series(1, $1) AS i
	`, benchmarkNests); err != nil {
		b.Fatalf("seed nests: %v", err)
	}
	if _, err := pool.Exec(context.Background(), `
		INSERT INTO nest_tags (nest_id, tag)
		SELECT nest_id, 'community' FROM nests
	`); err != nil {
		b.Fatalf("seed community tags: %v", err)
	}
	if _, err := pool.Exec(context.Background(), `
		INSERT INTO nest_tags (nest_id, tag)
		SELECT nest_id, 'gaming' FROM nests WHERE right(nest_id, 1)::int % 2 = 0
	`); err != nil {
		b.Fatalf("seed gaming tags: %v", err)
	}

	st := New(pool)
	ctx := context.Background()
	queries := []struct {
		name  string
		query SearchQuery
	}{
		{name: "text", query: SearchQuery{Text: "gaming", Sort: SearchSortName, Limit: 50}},
		{name: "tag", query: SearchQuery{Tags: []string{"community"}, Sort: SearchSortName, Limit: 50}},
		{name: "feature", query: SearchQuery{Features: []string{"media"}, Sort: SearchSortName, Limit: 50}},
		{name: "last_seen", query: SearchQuery{Sort: SearchSortLastSeen, Limit: 50}},
		{name: "created", query: SearchQuery{Sort: SearchSortCreated, Limit: 50}},
	}
	for _, item := range queries {
		b.Run(item.name, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				rows, err := st.SearchNests(ctx, item.query)
				if err != nil {
					b.Fatalf("search: %v", err)
				}
				if len(rows) == 0 {
					b.Fatal("search returned no rows")
				}
			}
		})
	}
}
