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
	"mime"
	"net/http"
	"strconv"
	"time"

	"github.com/gofiber/fiber/v3"

	"github.com/huginn/huginn-flock/internal/protocol"
)

const maxJSONBody = 64 << 10

// Stable REST error codes from the protocol error catalog.
const (
	CodeInvalidRequest       = "invalid_request"
	CodeInvalidCursor        = "invalid_cursor"
	CodeMethodNotAllowed     = "method_not_allowed"
	CodeUnauthorized         = "unauthorized"
	CodeInvalidSignature     = "invalid_signature"
	CodeChallengeExpired     = "challenge_expired"
	CodeForbidden            = "forbidden"
	CodeNotFound             = "not_found"
	CodeConflict             = "conflict"
	CodePayloadTooLarge      = "payload_too_large"
	CodeUnsupportedMediaType = "unsupported_media_type"
	CodeVerificationFailed   = "verification_failed"
	CodeRateLimited          = "rate_limited"
	CodeInternal             = "internal"
	CodeUnavailable          = "unavailable"
)

// APIError is a protocol-shaped error returned by a handler. The Fiber error
// handler renders it as the shared error envelope.
type APIError struct {
	Status  int
	Code    string
	Message string
	Details map[string]any
}

func (e *APIError) Error() string {
	return e.Code + ": " + e.Message
}

// NewAPIError builds an error with no details.
func NewAPIError(status int, code, message string) *APIError {
	return &APIError{Status: status, Code: code, Message: message}
}

// WithDetail returns a copy carrying one detail key.
func (e *APIError) WithDetail(key string, value any) *APIError {
	clone := *e
	clone.Details = map[string]any{key: value}
	return &clone
}

// rateLimited renders the shared 429 envelope with a Retry-After header.
func rateLimited(c fiber.Ctx, retryAfter time.Duration) *APIError {
	if retryAfter <= 0 {
		retryAfter = time.Second
	}
	seconds := int((retryAfter + time.Second - 1) / time.Second)
	c.Set("Retry-After", strconv.Itoa(seconds))
	err := NewAPIError(http.StatusTooManyRequests, CodeRateLimited, "Too many requests.")
	err.Details = map[string]any{"retry_after": seconds}
	return err
}

func invalidRequest(field, reason string) *APIError {
	err := NewAPIError(http.StatusBadRequest, CodeInvalidRequest, "The request body is invalid.")
	if field != "" {
		err = err.WithDetail("field", field)
	}
	if reason != "" {
		if err.Details == nil {
			err.Details = map[string]any{}
		}
		err.Details["reason"] = reason
	}
	return err
}

// errorEnvelope is the single error response shape.
type errorEnvelope struct {
	Error errorDetail `json:"error"`
}

type errorDetail struct {
	Code      string         `json:"code"`
	Message   string         `json:"message"`
	Details   map[string]any `json:"details"`
	RequestID string         `json:"request_id"`
}

// statusCode maps an arbitrary handler error to its HTTP status.
func statusCode(err error) int {
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		return apiErr.Status
	}
	var fiberErr *fiber.Error
	if errors.As(err, &fiberErr) {
		return fiberErr.Code
	}
	return fiber.StatusInternalServerError
}

// codeForStatus picks the protocol code used when Fiber itself raises an error.
func codeForStatus(status int) string {
	switch status {
	case http.StatusBadRequest:
		return CodeInvalidRequest
	case http.StatusUnauthorized:
		return CodeUnauthorized
	case http.StatusForbidden:
		return CodeForbidden
	case http.StatusNotFound:
		return CodeNotFound
	case http.StatusMethodNotAllowed:
		return CodeMethodNotAllowed
	case http.StatusConflict:
		return CodeConflict
	case http.StatusRequestEntityTooLarge:
		return CodePayloadTooLarge
	case http.StatusUnsupportedMediaType:
		return CodeUnsupportedMediaType
	case http.StatusUnprocessableEntity:
		return CodeVerificationFailed
	case http.StatusTooManyRequests:
		return CodeRateLimited
	case http.StatusServiceUnavailable:
		return CodeUnavailable
	default:
		if status >= 500 {
			return CodeInternal
		}
		return CodeInvalidRequest
	}
}

func (s *server) errorHandler(c fiber.Ctx, err error) error {
	status := statusCode(err)
	code := codeForStatus(status)
	message := http.StatusText(status)
	var details map[string]any

	var apiErr *APIError
	if errors.As(err, &apiErr) {
		status = apiErr.Status
		code = apiErr.Code
		message = apiErr.Message
		details = apiErr.Details
	} else {
		var fiberErr *fiber.Error
		if errors.As(err, &fiberErr) {
			message = fiberErr.Message
		}
	}

	if status >= fiber.StatusInternalServerError {
		s.logger.Error("request failed",
			"request_id", requestIDFromContext(c),
			"method", c.Method(),
			"path", c.Path(),
			"error", err,
		)
		message = http.StatusText(status)
		details = nil
	}

	return c.Status(status).JSON(errorEnvelope{
		Error: errorDetail{
			Code:      code,
			Message:   message,
			Details:   details,
			RequestID: requestIDFromContext(c),
		},
	})
}

// decodeJSON enforces the protocol JSON content type and size limit before
// decoding a request body.
func decodeJSON(c fiber.Ctx, dst any) error {
	contentType := c.Get(fiber.HeaderContentType)
	mediaType, _, err := mime.ParseMediaType(contentType)
	if err != nil || mediaType != "application/json" {
		e := NewAPIError(http.StatusUnsupportedMediaType, CodeUnsupportedMediaType, "The request content type must be application/json.")
		e.Details = map[string]any{"accepted": []string{"application/json"}}
		return e
	}
	if len(c.Body()) > maxJSONBody {
		e := NewAPIError(http.StatusRequestEntityTooLarge, CodePayloadTooLarge, "The request body is too large.")
		e.Details = map[string]any{"max_bytes": maxJSONBody}
		return e
	}
	if len(c.Body()) == 0 {
		return invalidRequest("", "the request body is required")
	}
	if err := c.Bind().Body(dst); err != nil {
		return invalidRequest("", "the request body is not valid JSON")
	}
	return nil
}

// specVersionHeader is applied to every response, including errors.
func specVersionHeader() fiber.Handler {
	return func(c fiber.Ctx) error {
		c.Set("Huginn-Spec-Version", protocol.SpecVersion)
		return c.Next()
	}
}
