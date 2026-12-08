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
	"log/slog"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/requestid"
)

func requestIDFromContext(c fiber.Ctx) string {
	return requestid.FromContext(c)
}

// requestLogger logs one structured line per request without request bodies,
// query strings, tokens, or signatures.
func requestLogger(logger *slog.Logger) fiber.Handler {
	return func(c fiber.Ctx) error {
		start := time.Now()
		err := c.Next()
		duration := time.Since(start)

		status := c.Response().StatusCode()
		if err != nil {
			status = statusCode(err)
		}

		attrs := []any{
			"request_id", requestIDFromContext(c),
			"method", c.Method(),
			"path", c.Path(),
			"status", status,
			"duration_ms", float64(duration.Microseconds()) / 1000,
			"ip", c.IP(),
		}

		if err != nil && status >= fiber.StatusInternalServerError {
			logger.Error("request completed with error",
				append(attrs, "error", err)...,
			)
			return err
		}
		logger.Info("request", attrs...)
		return err
	}
}

// observeMetrics records method, route pattern, status, latency, and in-flight
// requests. A nil metrics collector makes the middleware a no-op.
func (s *server) observeMetrics() fiber.Handler {
	return func(c fiber.Ctx) error {
		if s.metrics == nil {
			return c.Next()
		}
		start := time.Now()
		s.metrics.InFlightInc()
		defer s.metrics.InFlightDec()

		err := c.Next()
		status := c.Response().StatusCode()
		if err != nil {
			status = statusCode(err)
		}
		route := "unmatched"
		if c.Matched() {
			if matched := c.Route(); matched != nil && matched.Path != "" {
				route = matched.Path
			}
		}
		s.metrics.ObserveRequest(c.Method(), route, status, time.Since(start))
		return err
	}
}

// securityHeaders applies conservative headers to every response. The API is
// JSON-only, so the CSP denies all resource loading and framing.
func securityHeaders() fiber.Handler {
	return func(c fiber.Ctx) error {
		c.Set("X-Content-Type-Options", "nosniff")
		c.Set("X-Frame-Options", "DENY")
		c.Set("Referrer-Policy", "no-referrer")
		c.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'; base-uri 'none'")
		return c.Next()
	}
}
