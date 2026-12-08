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
	"time"

	"github.com/gofiber/fiber/v3"

	"github.com/huginn/huginn-flock/internal/registry"
	"github.com/huginn/huginn-flock/internal/store"
)

const timestampFormat = "2006-01-02T15:04:05.000Z"

type challengeRequest struct {
	NestID string `json:"nest_id"`
	Action string `json:"action"`
	URL    string `json:"url"`
}

type challengeResponse struct {
	NestID    string `json:"nest_id"`
	Action    string `json:"action"`
	URL       string `json:"url"`
	Challenge string `json:"challenge"`
	ExpiresAt string `json:"expires_at"`
}

type signedActionRequest struct {
	NestID    string `json:"nest_id"`
	Action    string `json:"action"`
	URL       string `json:"url"`
	PublicKey string `json:"public_key"`
	Challenge string `json:"challenge"`
	Timestamp string `json:"timestamp"`
	Signature string `json:"signature"`
}

func (r signedActionRequest) action() registry.SignedAction {
	return registry.SignedAction{
		NestID:    r.NestID,
		Action:    r.Action,
		URL:       r.URL,
		PublicKey: r.PublicKey,
		Challenge: r.Challenge,
		Timestamp: r.Timestamp,
		Signature: r.Signature,
	}
}

type apiDescriptor struct {
	Versions []string `json:"versions"`
	BaseURL  string   `json:"base_url"`
}

type gatewayDescriptor struct {
	Versions []string `json:"versions"`
	URL      string   `json:"url"`
}

type limitsResponse struct {
	MessageLength int `json:"message_length"`
	AttachmentMB  int `json:"attachment_mb"`
}

type softwareResponse struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

type listingResponse struct {
	NestID      string            `json:"nest_id"`
	URL         string            `json:"url"`
	Name        string            `json:"name"`
	Description *string           `json:"description"`
	IconURL     *string           `json:"icon_url"`
	Tags        []string          `json:"tags"`
	SpecVersion string            `json:"spec_version"`
	PublicKey   string            `json:"public_key"`
	API         apiDescriptor     `json:"api"`
	Gateway     gatewayDescriptor `json:"gateway"`
	Features    map[string]bool   `json:"features"`
	Limits      *limitsResponse   `json:"limits,omitempty"`
	Software    *softwareResponse `json:"software,omitempty"`
	Status      string            `json:"status"`
	VerifiedAt  string            `json:"verified_at"`
	LastSeenAt  string            `json:"last_seen_at"`
	CreatedAt   string            `json:"created_at"`
	UpdatedAt   string            `json:"updated_at"`
}

func listingFromStore(nest *store.Nest) listingResponse {
	tags := nest.Tags
	if tags == nil {
		tags = []string{}
	}
	features := nest.Features
	if features == nil {
		features = map[string]bool{}
	}
	versions := nest.APIVersions
	if versions == nil {
		versions = []string{}
	}
	gatewayVersions := nest.GatewayVersions
	if gatewayVersions == nil {
		gatewayVersions = []string{}
	}
	response := listingResponse{
		NestID:      nest.NestID,
		URL:         nest.URL,
		Name:        nest.Name,
		Description: nest.Description,
		IconURL:     nest.IconURL,
		Tags:        tags,
		SpecVersion: nest.SpecVersion,
		PublicKey:   nest.PublicKey,
		API:         apiDescriptor{Versions: versions, BaseURL: nest.APIBaseURL},
		Gateway:     gatewayDescriptor{Versions: gatewayVersions, URL: nest.GatewayURL},
		Features:    features,
		Status:      nest.Status,
		VerifiedAt:  formatTimestamp(nest.VerifiedAt),
		LastSeenAt:  formatTimestamp(nest.LastSeenAt),
		CreatedAt:   formatTimestamp(nest.CreatedAt),
		UpdatedAt:   formatTimestamp(nest.UpdatedAt),
	}
	if nest.Limits != nil {
		response.Limits = &limitsResponse{
			MessageLength: nest.Limits.MessageLength,
			AttachmentMB:  nest.Limits.AttachmentMB,
		}
	}
	if nest.Software != nil {
		response.Software = &softwareResponse{Name: nest.Software.Name, Version: nest.Software.Version}
	}
	return response
}

func formatTimestamp(value time.Time) string {
	return value.UTC().Format(timestampFormat)
}

func (s *server) createChallenge(c fiber.Ctx) error {
	if s.registry == nil {
		return NewAPIError(http.StatusServiceUnavailable, CodeUnavailable, "Registry is unavailable.")
	}
	var request challengeRequest
	if err := decodeJSON(c, &request); err != nil {
		return err
	}
	response, err := s.registry.IssueChallenge(c.Context(), registry.ChallengeRequest{
		NestID: request.NestID,
		Action: request.Action,
		URL:    request.URL,
	})
	if err != nil {
		return s.registryError(c, err)
	}
	return c.JSON(challengeResponse{
		NestID:    response.NestID,
		Action:    response.Action,
		URL:       response.URL,
		Challenge: response.Challenge,
		ExpiresAt: formatTimestamp(response.ExpiresAt),
	})
}

func (s *server) registerNest(c fiber.Ctx) error {
	if s.registry == nil {
		return NewAPIError(http.StatusServiceUnavailable, CodeUnavailable, "Registry is unavailable.")
	}
	var request signedActionRequest
	if err := decodeJSON(c, &request); err != nil {
		return err
	}
	nest, err := s.registry.Register(c.Context(), request.action())
	if err != nil {
		return s.registryError(c, err)
	}
	return c.Status(http.StatusCreated).JSON(listingFromStore(nest))
}

func (s *server) updateNest(c fiber.Ctx) error {
	if s.registry == nil {
		return NewAPIError(http.StatusServiceUnavailable, CodeUnavailable, "Registry is unavailable.")
	}
	var request signedActionRequest
	if err := decodeJSON(c, &request); err != nil {
		return err
	}
	nest, err := s.registry.Update(c.Context(), c.Params("nest_id"), request.action())
	if err != nil {
		return s.registryError(c, err)
	}
	return c.JSON(listingFromStore(nest))
}

func (s *server) deleteNest(c fiber.Ctx) error {
	if s.registry == nil {
		return NewAPIError(http.StatusServiceUnavailable, CodeUnavailable, "Registry is unavailable.")
	}
	var request signedActionRequest
	if err := decodeJSON(c, &request); err != nil {
		return err
	}
	if err := s.registry.Delete(c.Context(), c.Params("nest_id"), request.action()); err != nil {
		return s.registryError(c, err)
	}
	return c.SendStatus(http.StatusNoContent)
}

func (s *server) registryError(c fiber.Ctx, err error) error {
	var registryErr *registry.Error
	if !errors.As(err, &registryErr) {
		s.logger.Error("registry failure",
			"request_id", requestIDFromContext(c),
			"error", err,
		)
		return NewAPIError(http.StatusInternalServerError, CodeInternal, "Internal server error.")
	}

	switch registryErr.Kind {
	case registry.KindInvalidRequest:
		return invalidRequest(registryErr.Field, registryErr.Message)
	case registry.KindInvalidSignature:
		return NewAPIError(http.StatusUnauthorized, CodeInvalidSignature, "The signature does not verify.")
	case registry.KindChallengeExpired:
		return NewAPIError(http.StatusUnauthorized, CodeChallengeExpired, "The challenge is expired, used, or unknown.")
	case registry.KindNotFound:
		return NewAPIError(http.StatusNotFound, CodeNotFound, "The requested resource was not found.")
	case registry.KindConflict:
		return NewAPIError(http.StatusConflict, CodeConflict, "The request conflicts with the current state.")
	case registry.KindVerificationFailed:
		apiErr := NewAPIError(http.StatusUnprocessableEntity, CodeVerificationFailed, "The nest well-known document could not be verified.")
		apiErr.Details = map[string]any{"reason": registryErr.Reason}
		if registryErr.URL != "" {
			apiErr.Details["url"] = registryErr.URL
		}
		return apiErr
	case registry.KindRateLimited:
		retryAfter := s.registry.RetryAfter()
		if retryAfter <= 0 {
			retryAfter = time.Minute
		}
		seconds := int((retryAfter + time.Second - 1) / time.Second)
		c.Set("Retry-After", strconv.Itoa(seconds))
		apiErr := NewAPIError(http.StatusTooManyRequests, CodeRateLimited, "Too many requests.")
		apiErr.Details = map[string]any{"retry_after": seconds}
		return apiErr
	default:
		if registryErr.Err != nil {
			s.logger.Error("registry internal failure",
				"request_id", requestIDFromContext(c),
				"error", registryErr.Err,
			)
		}
		return NewAPIError(http.StatusInternalServerError, CodeInternal, "Internal server error.")
	}
}
