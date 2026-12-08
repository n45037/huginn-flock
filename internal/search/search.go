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

// Package search implements public listing search, filter-bound opaque
// cursors, and the public detail lookup. It does not know about Fiber.
package search

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/huginn/huginn-flock/internal/id"
	"github.com/huginn/huginn-flock/internal/store"
)

// Public search bounds from the protocol listing endpoint.
const (
	DefaultLimit   = 50
	MaxLimit       = 100
	MaxQueryLength = 200
	MaxTags        = 10
	MaxFeatures    = 32
	MaxCursorSize  = 2048
)

const (
	cursorVersion  = 1
	cursorEndpoint = "flock-search-v1"
	defaultTTL     = 24 * time.Hour
)

var (
	// ErrInvalidParams marks a search request the service refuses to run.
	ErrInvalidParams = errors.New("invalid search parameters")
	// ErrInvalidCursor marks a malformed, expired, or filter-mismatched cursor.
	ErrInvalidCursor = errors.New("invalid cursor")
)

var (
	tagPattern        = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)
	featurePattern    = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	apiVersionPattern = regexp.MustCompile(`^v[1-9][0-9]*$`)
)

// Sort is a public listing order.
type Sort string

// Supported sort values.
const (
	SortName     Sort = "name"
	SortLastSeen Sort = "last_seen"
	SortCreated  Sort = "created"
)

// Params is a parsed public list request. Empty fields mean "no filter".
type Params struct {
	Query      string
	Tags       []string
	Features   []string
	APIVersion string
	Sort       Sort
	Limit      int
	Cursor     string
}

// Page is one public list page. Next is empty when no further page exists.
type Page struct {
	Items   []store.Nest
	Next    string
	HasMore bool
}

// Store is the data layer the search service needs.
type Store interface {
	SearchNests(ctx context.Context, query store.SearchQuery) ([]store.SearchRow, error)
	GetPublicNest(ctx context.Context, nestID string) (*store.Nest, error)
}

// Options configures a search service.
type Options struct {
	Store     Store
	Now       func() time.Time
	CursorTTL time.Duration
}

// Service runs public listing search.
type Service struct {
	store     Store
	now       func() time.Time
	cursorTTL time.Duration
}

// New builds a search service.
func New(opts Options) *Service {
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	ttl := opts.CursorTTL
	if ttl <= 0 {
		ttl = defaultTTL
	}
	return &Service{store: opts.Store, now: now, cursorTTL: ttl}
}

// Search returns one page of public listings. The cursor is bound to the
// normalized filter set and sort and expires after the configured TTL.
func (s *Service) Search(ctx context.Context, params Params) (Page, error) {
	params, err := normalize(params)
	if err != nil {
		return Page{}, err
	}

	var after *store.SearchKey
	if params.Cursor != "" {
		after, err = s.decodeCursor(params)
		if err != nil {
			return Page{}, err
		}
	}

	rows, err := s.store.SearchNests(ctx, store.SearchQuery{
		Text:       params.Query,
		Tags:       params.Tags,
		Features:   params.Features,
		APIVersion: params.APIVersion,
		Sort:       string(params.Sort),
		Limit:      params.Limit,
		After:      after,
	})
	if err != nil {
		return Page{}, fmt.Errorf("search nests: %w", err)
	}

	hasMore := len(rows) > params.Limit
	if hasMore {
		rows = rows[:params.Limit]
	}

	page := Page{
		Items:   make([]store.Nest, len(rows)),
		HasMore: hasMore,
	}
	for i, row := range rows {
		page.Items[i] = row.Nest
	}
	if hasMore && len(rows) > 0 {
		page.Next, err = s.encodeCursor(params, rows[len(rows)-1])
		if err != nil {
			return Page{}, err
		}
	}
	return page, nil
}

// Get returns a public listing. Unknown and delisted records both return
// store.ErrNotFound.
func (s *Service) Get(ctx context.Context, nestID string) (*store.Nest, error) {
	return s.store.GetPublicNest(ctx, nestID)
}

func normalize(params Params) (Params, error) {
	params.Query = strings.TrimSpace(params.Query)
	if !utf8.ValidString(params.Query) || strings.IndexByte(params.Query, 0) >= 0 {
		return Params{}, ErrInvalidParams
	}
	if utf8.RuneCountInString(params.Query) > MaxQueryLength {
		return Params{}, ErrInvalidParams
	}

	switch params.Sort {
	case "":
		params.Sort = SortName
	case SortName, SortLastSeen, SortCreated:
	default:
		return Params{}, ErrInvalidParams
	}

	if params.Limit == 0 {
		params.Limit = DefaultLimit
	}
	if params.Limit < 1 || params.Limit > MaxLimit {
		return Params{}, ErrInvalidParams
	}

	tags, err := canonicalValues(params.Tags, validateTag)
	if err != nil || len(tags) > MaxTags {
		return Params{}, ErrInvalidParams
	}
	features, err := canonicalValues(params.Features, validateFeature)
	if err != nil || len(features) > MaxFeatures {
		return Params{}, ErrInvalidParams
	}
	if params.APIVersion != "" && !apiVersionPattern.MatchString(params.APIVersion) {
		return Params{}, ErrInvalidParams
	}

	params.Tags = tags
	params.Features = features
	return params, nil
}

func validateTag(value string) bool {
	return len(value) >= 1 && len(value) <= 32 && tagPattern.MatchString(value)
}

func validateFeature(value string) bool {
	return featurePattern.MatchString(value)
}

// ValidTag reports whether value is an accepted lowercase tag slug.
func ValidTag(value string) bool { return validateTag(value) }

// ValidFeature reports whether value is an accepted feature flag name.
func ValidFeature(value string) bool { return validateFeature(value) }

// ValidAPIVersion reports whether value is an accepted REST API version.
func ValidAPIVersion(value string) bool { return apiVersionPattern.MatchString(value) }

// canonicalValues validates, de-duplicates, and sorts a repeatable filter so
// equivalent requests produce the same cursor fingerprint.
func canonicalValues(values []string, valid func(string) bool) ([]string, error) {
	if len(values) == 0 {
		return nil, nil
	}
	out := make([]string, 0, len(values))
	for _, value := range values {
		if !valid(value) {
			return nil, ErrInvalidParams
		}
		if !slices.Contains(out, value) {
			out = append(out, value)
		}
	}
	slices.Sort(out)
	return out, nil
}

type cursorPayload struct {
	Version   int    `json:"v"`
	Sort      Sort   `json:"s"`
	Filter    string `json:"f"`
	ExpiresAt int64  `json:"e"`
	Name      string `json:"n,omitempty"`
	Time      string `json:"t,omitempty"`
	NestID    string `json:"id"`
}

func (s *Service) encodeCursor(params Params, row store.SearchRow) (string, error) {
	payload := cursorPayload{
		Version:   cursorVersion,
		Sort:      params.Sort,
		Filter:    filterFingerprint(params),
		ExpiresAt: s.now().Add(s.cursorTTL).Unix(),
		NestID:    row.Nest.NestID,
	}
	switch params.Sort {
	case SortName:
		payload.Name = row.NameKey
	case SortLastSeen, SortCreated:
		payload.Time = row.SortTime.UTC().Format(time.RFC3339Nano)
	}

	raw, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("encode cursor: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

func (s *Service) decodeCursor(params Params) (*store.SearchKey, error) {
	if len(params.Cursor) > MaxCursorSize {
		return nil, ErrInvalidCursor
	}
	raw, err := base64.RawURLEncoding.DecodeString(params.Cursor)
	if err != nil {
		return nil, ErrInvalidCursor
	}
	var payload cursorPayload
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, ErrInvalidCursor
	}
	if payload.Version != cursorVersion ||
		payload.Sort != params.Sort ||
		payload.Filter != filterFingerprint(params) ||
		payload.ExpiresAt <= s.now().Unix() ||
		!id.HasPrefix("nst", payload.NestID) {
		return nil, ErrInvalidCursor
	}

	key := &store.SearchKey{NestID: payload.NestID}
	switch params.Sort {
	case SortName:
		if payload.Name == "" {
			return nil, ErrInvalidCursor
		}
		key.Name = payload.Name
	case SortLastSeen, SortCreated:
		value, err := time.Parse(time.RFC3339Nano, payload.Time)
		if err != nil {
			return nil, ErrInvalidCursor
		}
		key.Time = value
	}
	return key, nil
}

// filterFingerprint binds a cursor to the endpoint, sort, and exact normalized
// filter set. Length prefixes keep adjacent filter values unambiguous.
func filterFingerprint(params Params) string {
	hash := sha256.New()
	write := func(value string) {
		_, _ = fmt.Fprintf(hash, "%d:%s\n", len(value), value)
	}
	write(cursorEndpoint)
	write(string(params.Sort))
	write(params.Query)
	for _, tag := range params.Tags {
		write("tag:" + tag)
	}
	for _, feature := range params.Features {
		write("feature:" + feature)
	}
	write("api:" + params.APIVersion)
	return hex.EncodeToString(hash.Sum(nil))
}
