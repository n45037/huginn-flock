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
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Search sort values from the protocol listing endpoint.
const (
	SearchSortName     = "name"
	SearchSortLastSeen = "last_seen"
	SearchSortCreated  = "created"
)

// SearchQuery is a fully parsed public listing search. All values are
// parameterized before they reach PostgreSQL.
type SearchQuery struct {
	Text       string
	Tags       []string
	Features   []string
	APIVersion string
	Sort       string
	Limit      int
	After      *SearchKey
}

// SearchKey is the last item of a previous page. Only the fields used by the
// active sort are read.
type SearchKey struct {
	Name   string
	Time   time.Time
	NestID string
}

// SearchRow is one listing plus the exact ordering keys PostgreSQL computed.
// NameKey is lower(name) so a cursor never has to reproduce PostgreSQL's case
// mapping for non-ASCII names.
type SearchRow struct {
	Nest     Nest
	NameKey  string
	SortTime time.Time
}

// SearchNests returns public listings (listed or unreachable) matching every
// supplied filter. The result is ordered by the requested sort with nest_id as
// the tie-breaker and contains at most Limit+1 rows so callers can detect a
// further page without a second query. Delisted records are never returned.
func (s *Store) SearchNests(ctx context.Context, query SearchQuery) ([]SearchRow, error) {
	sort := query.Sort
	if sort == "" {
		sort = SearchSortName
	}
	limit := query.Limit
	if limit <= 0 {
		return nil, errors.New("search limit must be positive")
	}

	args := make([]any, 0, 8)
	addArg := func(value any) string {
		args = append(args, value)
		return "$" + strconv.Itoa(len(args))
	}

	clauses := []string{"status <> 'delisted'"}

	if query.Text != "" {
		text := addArg(query.Text)
		pattern := addArg("%" + escapeLike(query.Text) + "%")
		clauses = append(clauses, fmt.Sprintf(
			`(search_vector @@ plainto_tsquery('simple', %s) OR name ILIKE %s ESCAPE '!' OR coalesce(description, '') ILIKE %s ESCAPE '!')`,
			text, pattern, pattern,
		))
	}
	for _, tag := range query.Tags {
		clauses = append(clauses, fmt.Sprintf(
			`EXISTS (SELECT 1 FROM nest_tags nt WHERE nt.nest_id = nests.nest_id AND nt.tag = %s)`,
			addArg(tag),
		))
	}
	if len(query.Features) > 0 {
		features := make(map[string]bool, len(query.Features))
		for _, feature := range query.Features {
			features[feature] = true
		}
		encoded, err := json.Marshal(features)
		if err != nil {
			return nil, fmt.Errorf("encode feature filter: %w", err)
		}
		clauses = append(clauses, fmt.Sprintf(`features @> %s::jsonb`, addArg(encoded)))
	}
	if query.APIVersion != "" {
		clauses = append(clauses, fmt.Sprintf(`%s = ANY(api_versions)`, addArg(query.APIVersion)))
	}

	var order string
	switch sort {
	case SearchSortName:
		order = "lower(name) ASC, nest_id ASC"
		if query.After != nil {
			name := addArg(query.After.Name)
			nestID := addArg(query.After.NestID)
			clauses = append(clauses, fmt.Sprintf(
				`(lower(name) > %s OR (lower(name) = %s AND nest_id > %s))`,
				name, name, nestID,
			))
		}
	case SearchSortLastSeen:
		order = "last_seen_at DESC, nest_id ASC"
		if query.After != nil {
			seen := addArg(query.After.Time)
			nestID := addArg(query.After.NestID)
			clauses = append(clauses, fmt.Sprintf(
				`(last_seen_at < %s OR (last_seen_at = %s AND nest_id > %s))`,
				seen, seen, nestID,
			))
		}
	case SearchSortCreated:
		order = "created_at DESC, nest_id ASC"
		if query.After != nil {
			created := addArg(query.After.Time)
			nestID := addArg(query.After.NestID)
			clauses = append(clauses, fmt.Sprintf(
				`(created_at < %s OR (created_at = %s AND nest_id > %s))`,
				created, created, nestID,
			))
		}
	default:
		return nil, fmt.Errorf("unsupported search sort %q", sort)
	}

	limitArg := addArg(limit + 1)
	statement := `SELECT ` + nestColumns + `, lower(name) FROM nests WHERE ` +
		strings.Join(clauses, " AND ") + ` ORDER BY ` + order + ` LIMIT ` + limitArg

	rows, err := s.pool.Query(ctx, statement, args...)
	if err != nil {
		return nil, fmt.Errorf("search nests: %w", err)
	}
	defer rows.Close()

	results := make([]SearchRow, 0, limit+1)
	for rows.Next() {
		var nameKey string
		nest, err := scanNestExtras(rows, &nameKey)
		if err != nil {
			return nil, fmt.Errorf("scan search row: %w", err)
		}
		row := SearchRow{Nest: *nest, NameKey: nameKey}
		switch sort {
		case SearchSortLastSeen:
			row.SortTime = nest.LastSeenAt
		case SearchSortCreated:
			row.SortTime = nest.CreatedAt
		}
		results = append(results, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate search rows: %w", err)
	}

	nests := make([]*Nest, len(results))
	for i := range results {
		nests[i] = &results[i].Nest
	}
	if err := s.loadTagsForNests(ctx, nests); err != nil {
		return nil, err
	}
	return results, nil
}

// GetPublicNest returns a listed or unreachable record. Unknown and delisted
// records both return ErrNotFound so the public API cannot reveal hidden rows.
func (s *Store) GetPublicNest(ctx context.Context, nestID string) (*Nest, error) {
	nest, err := scanNest(s.pool.QueryRow(ctx,
		selectNest+` WHERE nest_id = $1 AND status <> 'delisted'`, nestID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get public nest: %w", err)
	}
	if err := s.loadTags(ctx, nest); err != nil {
		return nil, err
	}
	return nest, nil
}

func (s *Store) loadTagsForNests(ctx context.Context, nests []*Nest) error {
	if len(nests) == 0 {
		return nil
	}
	ids := make([]string, len(nests))
	for i, nest := range nests {
		ids[i] = nest.NestID
	}

	rows, err := s.pool.Query(ctx, `
		SELECT nest_id, tag FROM nest_tags
		WHERE nest_id = ANY($1::text[])
		ORDER BY nest_id, tag
	`, ids)
	if err != nil {
		return fmt.Errorf("load tags for nests: %w", err)
	}
	defer rows.Close()

	tags := make(map[string][]string, len(nests))
	for rows.Next() {
		var nestID, tag string
		if err := rows.Scan(&nestID, &tag); err != nil {
			return fmt.Errorf("scan batch tag: %w", err)
		}
		tags[nestID] = append(tags[nestID], tag)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate batch tags: %w", err)
	}
	for _, nest := range nests {
		nest.Tags = tags[nest.NestID]
	}
	return nil
}

var likeEscaper = strings.NewReplacer("!", "!!", "%", "!%", "_", "!_")

// escapeLike makes user text literal inside an ILIKE pattern with ESCAPE '!'.
func escapeLike(value string) string {
	return likeEscaper.Replace(value)
}
