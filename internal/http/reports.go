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

	"github.com/gofiber/fiber/v3"

	"github.com/huginn/huginn-flock/internal/admin"
	"github.com/huginn/huginn-flock/internal/id"
	"github.com/huginn/huginn-flock/internal/store"
)

type reportCreateRequest struct {
	Reason  string  `json:"reason"`
	Details *string `json:"details"`
}

type reportResponse struct {
	ID        string  `json:"id"`
	NestID    string  `json:"nest_id"`
	Reason    string  `json:"reason"`
	Details   *string `json:"details"`
	Status    string  `json:"status"`
	CreatedAt string  `json:"created_at"`
	UpdatedAt string  `json:"updated_at"`
}

func reportFromStore(report *store.Report) reportResponse {
	return reportResponse{
		ID:        report.ID,
		NestID:    report.NestID,
		Reason:    report.Reason,
		Details:   report.Details,
		Status:    report.Status,
		CreatedAt: formatTimestamp(report.CreatedAt),
		UpdatedAt: formatTimestamp(report.UpdatedAt),
	}
}

func (s *server) createReport(c fiber.Ctx) error {
	if s.admin == nil {
		return NewAPIError(http.StatusServiceUnavailable, CodeUnavailable, "Moderation is unavailable.")
	}

	nestID := c.Params("nest_id")
	if !id.HasPrefix("nst", nestID) {
		return invalidRequest("nest_id", "must be a nest ID")
	}

	var request reportCreateRequest
	if err := decodeJSON(c, &request); err != nil {
		return err
	}
	if !admin.ValidReportReason(request.Reason) {
		return invalidRequest("reason", "must be 1 to 64 lowercase snake_case characters")
	}
	if !admin.ValidReportDetails(request.Details) {
		return invalidRequest("details", "must be at most 2000 characters")
	}

	report, err := s.admin.FileReport(c.Context(), admin.FileReportParams{
		NestID:          nestID,
		ReporterAddress: c.IP(),
		Reason:          request.Reason,
		Details:         request.Details,
	})
	if err != nil {
		switch {
		case errors.Is(err, store.ErrNotFound):
			return NewAPIError(http.StatusNotFound, CodeNotFound, "The requested resource was not found.")
		case errors.Is(err, store.ErrReportWindow):
			return rateLimited(c, admin.ReportDuplicateWindow)
		case errors.Is(err, admin.ErrInvalidParams):
			return invalidRequest("", "The report is invalid.")
		default:
			s.logger.Error("report creation failure",
				"request_id", requestIDFromContext(c),
				"error", err,
			)
			return NewAPIError(http.StatusInternalServerError, CodeInternal, "Internal server error.")
		}
	}
	return c.Status(http.StatusCreated).JSON(reportFromStore(report))
}
