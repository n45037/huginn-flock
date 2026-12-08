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
	"strconv"

	"github.com/gofiber/fiber/v3"

	"github.com/huginn/huginn-flock/internal/ratelimit"
)

// limitWith applies one in-memory limiter keyed by key. A nil limiter disables
// the check.
func (s *server) limitWith(bucket *ratelimit.Limiter, key func(fiber.Ctx) string) fiber.Handler {
	return func(c fiber.Ctx) error {
		if bucket == nil {
			return c.Next()
		}
		decision := bucket.Take(key(c))
		setRateLimitHeaders(c, decision)
		if !decision.Allowed {
			return rateLimited(c, decision.RetryAfter)
		}
		return c.Next()
	}
}

func setRateLimitHeaders(c fiber.Ctx, decision ratelimit.Decision) {
	// HTTP header names are case-insensitive; fasthttp emits X-Ratelimit-*.
	c.Set("X-RateLimit-Limit", strconv.Itoa(decision.Limit))
	c.Set("X-RateLimit-Remaining", strconv.Itoa(decision.Remaining))
	c.Set("X-RateLimit-Reset", strconv.FormatInt(decision.Reset.Unix(), 10))
}

func sourceKey(prefix string) func(fiber.Ctx) string {
	return func(c fiber.Ctx) string {
		return prefix + ":" + c.IP()
	}
}

func reportListingKey(c fiber.Ctx) string {
	return "report-listing:" + c.IP() + ":" + c.Params("nest_id")
}

// adminLimit rate-limits admin requests before authentication so failed bearer
// guesses are bounded too. Admin responses are never cacheable, including 429.
func (s *server) adminLimit() fiber.Handler {
	return func(c fiber.Ctx) error {
		c.Set(fiber.HeaderCacheControl, "no-store")
		if s.rateLimits.Admin == nil {
			return c.Next()
		}
		decision := s.rateLimits.Admin.Take("admin:" + c.IP())
		setRateLimitHeaders(c, decision)
		if !decision.Allowed {
			return rateLimited(c, decision.RetryAfter)
		}
		return c.Next()
	}
}
