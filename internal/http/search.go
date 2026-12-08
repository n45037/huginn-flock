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
	"errors"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/gofiber/fiber/v3"

	"github.com/huginn/huginn-flock/internal/id"
	"github.com/huginn/huginn-flock/internal/search"
	"github.com/huginn/huginn-flock/internal/store"
)

type pageResponse struct {
	Next    *string `json:"next"`
	Prev    *string `json:"prev"`
	HasMore bool    `json:"has_more"`
}

type listingListResponse struct {
	Items []listingResponse `json:"items"`
	Page  pageResponse      `json:"page"`
}

func (s *server) listNests(c fiber.Ctx) error {
	if s.search == nil {
		return NewAPIError(http.StatusServiceUnavailable, CodeUnavailable, "Search is unavailable.")
	}

	params, err := parseSearchParams(c)
	if err != nil {
		return err
	}

	page, err := s.search.Search(c.Context(), params)
	if err != nil {
		return s.searchError(c, err)
	}

	items := make([]listingResponse, len(page.Items))
	for i := range page.Items {
		items[i] = listingFromStore(&page.Items[i])
	}
	var next *string
	if page.Next != "" {
		next = &page.Next
	}

	return c.JSON(listingListResponse{
		Items: items,
		Page: pageResponse{
			Next:    next,
			Prev:    nil,
			HasMore: page.HasMore,
		},
	})
}

func (s *server) getNest(c fiber.Ctx) error {
	if s.search == nil {
		return NewAPIError(http.StatusServiceUnavailable, CodeUnavailable, "Search is unavailable.")
	}

	nestID := c.Params("nest_id")
	if !id.HasPrefix("nst", nestID) {
		return invalidRequest("nest_id", "must be a nest ID")
	}

	nest, err := s.search.Get(c.Context(), nestID)
	if errors.Is(err, store.ErrNotFound) {
		return NewAPIError(http.StatusNotFound, CodeNotFound, "The requested resource was not found.")
	}
	if err != nil {
		return s.searchError(c, err)
	}
	return c.JSON(listingFromStore(nest))
}

func parseSearchParams(c fiber.Ctx) (search.Params, error) {
	var params search.Params

	if value, present, err := singleQueryValue(c, "q"); err != nil {
		return params, err
	} else if present {
		value = strings.TrimSpace(value)
		if value == "" || !utf8.ValidString(value) || strings.IndexByte(value, 0) >= 0 ||
			utf8.RuneCountInString(value) > search.MaxQueryLength {
			return params, invalidRequest("q", "must be 1 to 200 characters after trimming")
		}
		params.Query = value
	}

	tags := queryValues(c, "tag")
	if len(tags) > search.MaxTags {
		return params, invalidRequest("tag", "at most 10 tags are allowed")
	}
	for _, tag := range tags {
		if !search.ValidTag(tag) {
			return params, invalidRequest("tag", "tags must be lowercase slugs of 1 to 32 characters")
		}
	}
	if duplicates := duplicateValues(tags); len(duplicates) > 0 {
		return params, invalidRequest("tag", "tags must be unique")
	}
	params.Tags = tags

	features := queryValues(c, "feature")
	if len(features) > search.MaxFeatures {
		return params, invalidRequest("feature", "at most 32 features are allowed")
	}
	for _, feature := range features {
		if !search.ValidFeature(feature) {
			return params, invalidRequest("feature", "features must be lowercase snake_case names")
		}
	}
	if duplicates := duplicateValues(features); len(duplicates) > 0 {
		return params, invalidRequest("feature", "features must be unique")
	}
	params.Features = features

	if value, present, err := singleQueryValue(c, "api_version"); err != nil {
		return params, err
	} else if present {
		if !search.ValidAPIVersion(value) {
			return params, invalidRequest("api_version", "must look like v1")
		}
		params.APIVersion = value
	}

	if value, present, err := singleQueryValue(c, "sort"); err != nil {
		return params, err
	} else if present {
		switch search.Sort(value) {
		case search.SortName, search.SortLastSeen, search.SortCreated:
			params.Sort = search.Sort(value)
		default:
			return params, invalidRequest("sort", "must be name, last_seen, or created")
		}
	}

	if value, present, err := singleQueryValue(c, "limit"); err != nil {
		return params, err
	} else if present {
		limit, convErr := strconv.Atoi(value)
		if convErr != nil || limit < 1 || limit > search.MaxLimit {
			return params, invalidRequest("limit", "must be an integer from 1 to 100")
		}
		params.Limit = limit
	}

	if value, present, err := singleQueryValue(c, "cursor"); err != nil {
		return params, err
	} else if present {
		if value == "" || len(value) > search.MaxCursorSize {
			return params, NewAPIError(http.StatusBadRequest, CodeInvalidCursor, "The cursor is invalid or expired.")
		}
		params.Cursor = value
	}

	return params, nil
}

// queryValues returns every value for a repeatable query parameter in request
// order. fasthttp exposes decoded values through QueryArgs.
func queryValues(c fiber.Ctx, key string) []string {
	raw := c.Request().URI().QueryArgs().PeekMulti(key)
	if len(raw) == 0 {
		return nil
	}
	values := make([]string, len(raw))
	for i, value := range raw {
		values[i] = string(value)
	}
	return values
}

func singleQueryValue(c fiber.Ctx, key string) (string, bool, error) {
	values := queryValues(c, key)
	if len(values) > 1 {
		return "", false, invalidRequest(key, "must be supplied at most once")
	}
	if len(values) == 0 {
		return "", false, nil
	}
	return values[0], true, nil
}

func duplicateValues(values []string) []string {
	seen := make(map[string]bool, len(values))
	var duplicates []string
	for _, value := range values {
		if seen[value] {
			duplicates = append(duplicates, value)
			continue
		}
		seen[value] = true
	}
	return duplicates
}

func (s *server) searchError(c fiber.Ctx, err error) error {
	switch {
	case errors.Is(err, search.ErrInvalidCursor):
		return NewAPIError(http.StatusBadRequest, CodeInvalidCursor, "The cursor is invalid or expired.")
	case errors.Is(err, search.ErrInvalidParams):
		return invalidRequest("", "The search parameters are invalid.")
	default:
		s.logger.Error("search failure",
			"request_id", requestIDFromContext(c),
			"error", err,
		)
		return NewAPIError(http.StatusInternalServerError, CodeInternal, "Internal server error.")
	}
}
