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

package admin

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/huginn/huginn-flock/internal/id"
	"github.com/huginn/huginn-flock/internal/store"
)

// Report bounds from the protocol.
const (
	MaxReportReasonLength  = 64
	MaxReportDetailsLength = 2000
	// ReportDuplicateWindow is the protocol's one-open-report window per source
	// and listing.
	ReportDuplicateWindow = 24 * time.Hour
)

// Report status values.
const (
	ReportStatusOpen      = store.ReportStatusOpen
	ReportStatusResolved  = store.ReportStatusResolved
	ReportStatusDismissed = store.ReportStatusDismissed
)

var reportReasonPattern = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

// ValidReportReason reports whether value is an accepted report reason token.
// Unknown tokens are accepted; the syntax is what v1 fixes.
func ValidReportReason(value string) bool {
	return len(value) >= 1 && len(value) <= MaxReportReasonLength && reportReasonPattern.MatchString(value)
}

// ValidReportDetails reports whether details fit the v1 bounds. A nil value is
// valid because details are optional.
func ValidReportDetails(details *string) bool {
	if details == nil {
		return true
	}
	return utf8.ValidString(*details) &&
		strings.IndexByte(*details, 0) < 0 &&
		utf8.RuneCountInString(*details) <= MaxReportDetailsLength
}

// ValidReportStatus reports whether status is one of the v1 report states.
func ValidReportStatus(status string) bool {
	switch status {
	case ReportStatusOpen, ReportStatusResolved, ReportStatusDismissed:
		return true
	default:
		return false
	}
}

// FileReportParams is one public abuse report request. ReporterAddress is the
// source address; it is hashed and never stored or returned raw.
type FileReportParams struct {
	NestID          string
	ReporterAddress string
	Reason          string
	Details         *string
}

// FileReport validates and stores an abuse report against a publicly visible
// listing. Unknown and delisted listings return store.ErrNotFound. A duplicate
// inside the open-report window returns store.ErrReportWindow.
func (s *Service) FileReport(ctx context.Context, params FileReportParams) (*store.Report, error) {
	if !id.HasPrefix("nst", params.NestID) {
		return nil, ErrInvalidParams
	}
	if !ValidReportReason(params.Reason) {
		return nil, ErrInvalidParams
	}
	if !ValidReportDetails(params.Details) {
		return nil, ErrInvalidParams
	}
	reportID, err := id.New("rpt")
	if err != nil {
		return nil, fmt.Errorf("generate report id: %w", err)
	}
	report, err := s.store.CreateReport(ctx, store.CreateReportParams{
		ID:              reportID,
		NestID:          params.NestID,
		Reason:          params.Reason,
		Details:         params.Details,
		ReporterHash:    s.hashReporter(params.ReporterAddress),
		Now:             s.now(),
		DuplicateWindow: ReportDuplicateWindow,
	})
	if err != nil {
		return nil, err
	}
	return report, nil
}

func (s *Service) hashReporter(address string) []byte {
	mac := hmac.New(sha256.New, s.reportSalt)
	_, _ = mac.Write([]byte(address))
	return mac.Sum(nil)
}
