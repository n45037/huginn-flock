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

// Package http exposes the flock HTTP API using Fiber.
package http

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"runtime/debug"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/recover"
	"github.com/gofiber/fiber/v3/middleware/requestid"
)

// APIVersion is the version of the public flock API served by this binary.
const APIVersion = "v1"

// Pinger reports whether the backing store is reachable.
type Pinger interface {
	Ping(ctx context.Context) error
}

// Options configures the HTTP server.
type Options struct {
	Name         string
	Logger       *slog.Logger
	Store        Pinger
	ReadTimeout  time.Duration
	WriteTimeout time.Duration
	IdleTimeout  time.Duration
	ReadyTimeout time.Duration
}

type server struct {
	name         string
	logger       *slog.Logger
	store        Pinger
	readyTimeout time.Duration
}

// New builds the Fiber application with routes and middleware.
func New(opts Options) *fiber.App {
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}
	readyTimeout := opts.ReadyTimeout
	if readyTimeout <= 0 {
		readyTimeout = 2 * time.Second
	}

	s := &server{
		name:         opts.Name,
		logger:       logger,
		store:        opts.Store,
		readyTimeout: readyTimeout,
	}

	app := fiber.New(fiber.Config{
		AppName:      opts.Name,
		ReadTimeout:  opts.ReadTimeout,
		WriteTimeout: opts.WriteTimeout,
		IdleTimeout:  opts.IdleTimeout,
		BodyLimit:    1 << 20,
		ErrorHandler: s.errorHandler,
	})

	app.Use(requestid.New())
	app.Use(requestLogger(logger))
	app.Use(recover.New(recover.Config{
		EnableStackTrace: true,
		StackTraceHandler: func(c fiber.Ctx, recovered any) {
			logger.Error("panic recovered",
				"request_id", requestid.FromContext(c),
				"panic", recovered,
				"stack", string(debug.Stack()),
			)
		},
	}))

	app.Get("/healthz", s.healthz)
	app.Get("/readyz", s.readyz)
	app.Get("/.well-known/huginn-flock.json", s.wellKnown)

	return app
}

type statusResponse struct {
	Status string `json:"status"`
}

func (s *server) healthz(c fiber.Ctx) error {
	return c.JSON(statusResponse{Status: "ok"})
}

func (s *server) readyz(c fiber.Ctx) error {
	if s.store == nil {
		return c.Status(fiber.StatusServiceUnavailable).JSON(statusResponse{Status: "unavailable"})
	}

	ctx, cancel := context.WithTimeout(c.Context(), s.readyTimeout)
	defer cancel()

	if err := s.store.Ping(ctx); err != nil {
		s.logger.Warn("readiness check failed",
			"request_id", requestid.FromContext(c),
			"error", err,
		)
		return c.Status(fiber.StatusServiceUnavailable).JSON(statusResponse{Status: "unavailable"})
	}
	return c.JSON(statusResponse{Status: "ready"})
}

type wellKnownFeatures struct {
	Registration bool `json:"registration"`
	HealthChecks bool `json:"health_checks"`
	Search       bool `json:"search"`
	Reports      bool `json:"reports"`
	Federation   bool `json:"federation"`
}

type wellKnownDocument struct {
	Name       string            `json:"name"`
	APIVersion string            `json:"api_version"`
	Features   wellKnownFeatures `json:"features"`
}

// wellKnownFeaturesForVersion reports capabilities implemented by this build.
// Update the flags as chunks land; the document shape is provisional until the
// protocol repository publishes the flock well-known schema.
func wellKnownFeaturesForVersion() wellKnownFeatures {
	return wellKnownFeatures{
		Registration: false,
		HealthChecks: false,
		Search:       false,
		Reports:      false,
		Federation:   false,
	}
}

func (s *server) wellKnown(c fiber.Ctx) error {
	c.Set(fiber.HeaderCacheControl, "public, max-age=300")
	return c.JSON(wellKnownDocument{
		Name:       s.name,
		APIVersion: APIVersion,
		Features:   wellKnownFeaturesForVersion(),
	})
}

type errorResponse struct {
	Error     string `json:"error"`
	RequestID string `json:"request_id,omitempty"`
}

func (s *server) errorHandler(c fiber.Ctx, err error) error {
	status := fiber.StatusInternalServerError
	message := http.StatusText(status)

	var fiberErr *fiber.Error
	if errors.As(err, &fiberErr) {
		status = fiberErr.Code
		message = fiberErr.Message
	}
	if status >= fiber.StatusInternalServerError {
		s.logger.Error("request failed",
			"request_id", requestid.FromContext(c),
			"method", c.Method(),
			"path", c.Path(),
			"error", err,
		)
		message = http.StatusText(status)
	}

	return c.Status(status).JSON(errorResponse{
		Error:     message,
		RequestID: requestid.FromContext(c),
	})
}
