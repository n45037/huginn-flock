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

	"github.com/huginn/huginn-flock/internal/admin"
	"github.com/huginn/huginn-flock/internal/id"
	"github.com/huginn/huginn-flock/internal/store"
)

const adminPrincipalKey = "flock.admin.principal"

type moderationRequest struct {
	Listed *bool   `json:"listed"`
	Reason *string `json:"reason"`
}

type reportStatusRequest struct {
	Status string `json:"status"`
}

type reportListResponse struct {
	Items []reportResponse `json:"items"`
	Page  pageResponse     `json:"page"`
}

func (s *server) adminAuth(permission admin.Permission) fiber.Handler {
	return func(c fiber.Ctx) error {
		c.Set(fiber.HeaderCacheControl, "no-store")

		if s.admin == nil {
			return NewAPIError(http.StatusServiceUnavailable, CodeUnavailable, "Moderation is unavailable.")
		}
		token, ok := bearerToken(c)
		if !ok {
			return NewAPIError(http.StatusUnauthorized, CodeUnauthorized, "The admin token is missing or invalid.")
		}
		principal, err := s.admin.Authenticate(c.Context(), token)
		if errors.Is(err, admin.ErrUnauthorized) {
			return NewAPIError(http.StatusUnauthorized, CodeUnauthorized, "The admin token is missing or invalid.")
		}
		if err != nil {
			s.logger.Error("admin authentication failure",
				"request_id", requestIDFromContext(c),
				"error", err,
			)
			return NewAPIError(http.StatusInternalServerError, CodeInternal, "Internal server error.")
		}
		if !principal.Has(permission) {
			return NewAPIError(http.StatusForbidden, CodeForbidden, "The admin token lacks the required capability.")
		}
		c.Locals(adminPrincipalKey, principal)
		return c.Next()
	}
}

func bearerToken(c fiber.Ctx) (string, bool) {
	fields := strings.Fields(c.Get(fiber.HeaderAuthorization))
	if len(fields) != 2 || !strings.EqualFold(fields[0], "Bearer") || fields[1] == "" {
		return "", false
	}
	return fields[1], true
}

func adminPrincipalFromContext(c fiber.Ctx) *admin.Principal {
	principal, _ := c.Locals(adminPrincipalKey).(*admin.Principal)
	return principal
}

func (s *server) adminListNests(c fiber.Ctx) error {
	params, err := parseAdminNestParams(c)
	if err != nil {
		return err
	}
	page, err := s.admin.ListNests(c.Context(), params)
	if err != nil {
		return s.adminError(c, err)
	}
	items := make([]listingResponse, len(page.Items))
	for i := range page.Items {
		items[i] = listingFromStore(&page.Items[i])
	}
	return c.JSON(listingListResponse{
		Items: items,
		Page:  adminPage(page.Next, page.HasMore),
	})
}

func (s *server) adminModerateNest(c fiber.Ctx) error {
	nestID := c.Params("nest_id")
	if !id.HasPrefix("nst", nestID) {
		return invalidRequest("nest_id", "must be a nest ID")
	}

	var request moderationRequest
	if err := decodeJSON(c, &request); err != nil {
		return err
	}
	if request.Listed == nil {
		return invalidRequest("listed", "is required")
	}
	if request.Reason != nil {
		if !utf8.ValidString(*request.Reason) || strings.IndexByte(*request.Reason, 0) >= 0 ||
			utf8.RuneCountInString(*request.Reason) > admin.MaxModerationReasonLength {
			return invalidRequest("reason", "must be at most 500 characters")
		}
	}

	principal := adminPrincipalFromContext(c)
	nest, err := s.admin.SetNestListed(c.Context(), principal.TokenID, admin.ModerationParams{
		NestID: nestID,
		Listed: *request.Listed,
		Reason: request.Reason,
	})
	if err != nil {
		return s.adminError(c, err)
	}
	return c.JSON(listingFromStore(nest))
}

func (s *server) adminListReports(c fiber.Ctx) error {
	params, err := parseAdminReportParams(c)
	if err != nil {
		return err
	}
	page, err := s.admin.ListReports(c.Context(), params)
	if err != nil {
		return s.adminError(c, err)
	}
	items := make([]reportResponse, len(page.Items))
	for i := range page.Items {
		items[i] = reportFromStore(&page.Items[i])
	}
	return c.JSON(reportListResponse{
		Items: items,
		Page:  adminPage(page.Next, page.HasMore),
	})
}

func (s *server) adminUpdateReport(c fiber.Ctx) error {
	reportID := c.Params("report_id")
	if !id.HasPrefix("rpt", reportID) {
		return invalidRequest("report_id", "must be a report ID")
	}

	var request reportStatusRequest
	if err := decodeJSON(c, &request); err != nil {
		return err
	}
	if !admin.ValidReportStatus(request.Status) {
		return invalidRequest("status", "must be open, resolved, or dismissed")
	}

	principal := adminPrincipalFromContext(c)
	report, err := s.admin.UpdateReportStatus(c.Context(), principal.TokenID, reportID, request.Status)
	if err != nil {
		return s.adminError(c, err)
	}
	return c.JSON(reportFromStore(report))
}

func parseAdminNestParams(c fiber.Ctx) (admin.NestListParams, error) {
	var params admin.NestListParams

	if value, present, err := singleQueryValue(c, "status"); err != nil {
		return params, err
	} else if present {
		if !admin.ValidListingStatus(value) {
			return params, invalidRequest("status", "must be listed, unreachable, or delisted")
		}
		params.Status = value
	}

	limit, err := parseAdminLimit(c)
	if err != nil {
		return params, err
	}
	params.Limit = limit

	cursor, err := parseAdminCursor(c)
	if err != nil {
		return params, err
	}
	params.Cursor = cursor
	return params, nil
}

func parseAdminReportParams(c fiber.Ctx) (admin.ReportListParams, error) {
	var params admin.ReportListParams

	if value, present, err := singleQueryValue(c, "status"); err != nil {
		return params, err
	} else if present {
		if !admin.ValidReportStatus(value) {
			return params, invalidRequest("status", "must be open, resolved, or dismissed")
		}
		params.Status = value
	}

	if value, present, err := singleQueryValue(c, "nest_id"); err != nil {
		return params, err
	} else if present {
		if !id.HasPrefix("nst", value) {
			return params, invalidRequest("nest_id", "must be a nest ID")
		}
		params.NestID = value
	}

	limit, err := parseAdminLimit(c)
	if err != nil {
		return params, err
	}
	params.Limit = limit

	cursor, err := parseAdminCursor(c)
	if err != nil {
		return params, err
	}
	params.Cursor = cursor
	return params, nil
}

func parseAdminLimit(c fiber.Ctx) (int, error) {
	value, present, err := singleQueryValue(c, "limit")
	if err != nil {
		return 0, err
	}
	if !present {
		return 0, nil
	}
	limit, convErr := strconv.Atoi(value)
	if convErr != nil || limit < 1 || limit > admin.MaxLimit {
		return 0, invalidRequest("limit", "must be an integer from 1 to 100")
	}
	return limit, nil
}

func parseAdminCursor(c fiber.Ctx) (string, error) {
	value, present, err := singleQueryValue(c, "cursor")
	if err != nil {
		return "", err
	}
	if !present {
		return "", nil
	}
	if value == "" || len(value) > admin.MaxCursorSize {
		return "", NewAPIError(http.StatusBadRequest, CodeInvalidCursor, "The cursor is invalid or expired.")
	}
	return value, nil
}

func adminPage(next string, hasMore bool) pageResponse {
	var nextPtr *string
	if next != "" {
		nextPtr = &next
	}
	return pageResponse{Next: nextPtr, Prev: nil, HasMore: hasMore}
}

func (s *server) adminError(c fiber.Ctx, err error) error {
	switch {
	case errors.Is(err, admin.ErrInvalidCursor):
		return NewAPIError(http.StatusBadRequest, CodeInvalidCursor, "The cursor is invalid or expired.")
	case errors.Is(err, admin.ErrInvalidParams):
		return invalidRequest("", "The admin request is invalid.")
	case errors.Is(err, store.ErrNotFound):
		return NewAPIError(http.StatusNotFound, CodeNotFound, "The requested resource was not found.")
	case errors.Is(err, store.ErrConflict):
		return NewAPIError(http.StatusConflict, CodeConflict, "The request conflicts with the current state.")
	default:
		s.logger.Error("admin moderation failure",
			"request_id", requestIDFromContext(c),
			"error", err,
		)
		return NewAPIError(http.StatusInternalServerError, CodeInternal, "Internal server error.")
	}
}
