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
	"log/slog"
	"runtime/debug"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/recover"
	"github.com/gofiber/fiber/v3/middleware/requestid"

	"github.com/huginn/huginn-flock/internal/admin"
	"github.com/huginn/huginn-flock/internal/metrics"
	"github.com/huginn/huginn-flock/internal/protocol"
	"github.com/huginn/huginn-flock/internal/ratelimit"
	"github.com/huginn/huginn-flock/internal/registry"
	"github.com/huginn/huginn-flock/internal/search"
	"github.com/huginn/huginn-flock/internal/store"
)

// Registry is the signed registration surface the HTTP layer needs.
type Registry interface {
	IssueChallenge(ctx context.Context, req registry.ChallengeRequest) (*registry.ChallengeResponse, error)
	Register(ctx context.Context, action registry.SignedAction) (*store.Nest, error)
	Update(ctx context.Context, pathNestID string, action registry.SignedAction) (*store.Nest, error)
	Delete(ctx context.Context, pathNestID string, action registry.SignedAction) error
	RetryAfter() time.Duration
}

// Search is the public discovery surface the HTTP layer needs.
type Search interface {
	Search(ctx context.Context, params search.Params) (search.Page, error)
	Get(ctx context.Context, nestID string) (*store.Nest, error)
}

// Admin is the moderation surface the HTTP layer needs.
type Admin interface {
	Authenticate(ctx context.Context, token string) (*admin.Principal, error)
	FileReport(ctx context.Context, params admin.FileReportParams) (*store.Report, error)
	ListNests(ctx context.Context, params admin.NestListParams) (admin.NestPage, error)
	SetNestListed(ctx context.Context, actor string, params admin.ModerationParams) (*store.Nest, error)
	ListReports(ctx context.Context, params admin.ReportListParams) (admin.ReportPage, error)
	UpdateReportStatus(ctx context.Context, actor, reportID, status string) (*store.Report, error)
}

// APIVersion is the version of the public flock API served by this binary.
const APIVersion = protocol.APIVersion

const (
	maxListingTags   = 10
	maxReportDetails = 2000
)

// Pinger reports whether the backing store is reachable.
type Pinger interface {
	Ping(ctx context.Context) error
}

// RateLimits groups the per-source limiters applied by the HTTP layer. A nil
// limiter disables that group, which is useful in tests.
type RateLimits struct {
	Search           *ratelimit.Limiter
	Registration     *ratelimit.Limiter
	Reports          *ratelimit.Limiter
	ReportPerListing *ratelimit.Limiter
	Admin            *ratelimit.Limiter
}

// Options configures the HTTP server.
type Options struct {
	Name                string
	Description         string
	PublicURL           string
	Version             string
	Logger              *slog.Logger
	Store               Pinger
	Registry            Registry
	Search              Search
	Admin               Admin
	RateLimits          RateLimits
	Metrics             *metrics.Metrics
	TrustProxy          bool
	TrustedProxies      []string
	HealthCheckInterval time.Duration
	ReadTimeout         time.Duration
	WriteTimeout        time.Duration
	IdleTimeout         time.Duration
	ReadyTimeout        time.Duration
}

type server struct {
	name                string
	description         string
	publicURL           string
	version             string
	logger              *slog.Logger
	store               Pinger
	registry            Registry
	search              Search
	admin               Admin
	rateLimits          RateLimits
	metrics             *metrics.Metrics
	healthCheckInterval time.Duration
	readyTimeout        time.Duration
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
	version := opts.Version
	if version == "" {
		version = "dev"
	}
	publicURL := strings.TrimSuffix(opts.PublicURL, "/")
	if publicURL == "" {
		publicURL = "http://localhost:8081"
	}
	healthCheckInterval := opts.HealthCheckInterval
	if healthCheckInterval <= 0 {
		healthCheckInterval = 5 * time.Minute
	}

	s := &server{
		name:                opts.Name,
		description:         opts.Description,
		publicURL:           publicURL,
		version:             version,
		logger:              logger,
		store:               opts.Store,
		registry:            opts.Registry,
		search:              opts.Search,
		admin:               opts.Admin,
		rateLimits:          opts.RateLimits,
		metrics:             opts.Metrics,
		healthCheckInterval: healthCheckInterval,
		readyTimeout:        readyTimeout,
	}

	app := fiber.New(fiber.Config{
		AppName:            opts.Name,
		ReadTimeout:        opts.ReadTimeout,
		WriteTimeout:       opts.WriteTimeout,
		IdleTimeout:        opts.IdleTimeout,
		BodyLimit:          1 << 20,
		ErrorHandler:       s.errorHandler,
		TrustProxy:         opts.TrustProxy,
		TrustProxyConfig:   fiber.TrustProxyConfig{Proxies: opts.TrustedProxies},
		ProxyHeader:        fiber.HeaderXForwardedFor,
		EnableIPValidation: true,
	})

	app.Use(specVersionHeader())
	app.Use(securityHeaders())
	app.Use(requestid.New())
	app.Use(requestLogger(logger))
	app.Use(recover.New(recover.Config{
		EnableStackTrace: true,
		StackTraceHandler: func(c fiber.Ctx, recovered any) {
			logger.Error("panic recovered",
				"request_id", requestIDFromContext(c),
				"panic", recovered,
				"stack", string(debug.Stack()),
			)
		},
	}))
	app.Use(s.observeMetrics())

	app.Get("/healthz", s.healthz)
	app.Get("/readyz", s.readyz)
	app.Get("/.well-known/huginn-flock.json", s.wellKnown)

	app.Post("/api/v1/challenges",
		s.limitWith(s.rateLimits.Registration, sourceKey("registration")), s.createChallenge)
	app.Post("/api/v1/nests",
		s.limitWith(s.rateLimits.Registration, sourceKey("registration")), s.registerNest)
	app.Get("/api/v1/nests",
		s.limitWith(s.rateLimits.Search, sourceKey("search")), s.listNests)
	app.Get("/api/v1/nests/:nest_id",
		s.limitWith(s.rateLimits.Search, sourceKey("search")), s.getNest)
	app.Post("/api/v1/nests/:nest_id/reports",
		s.limitWith(s.rateLimits.Reports, sourceKey("reports")),
		s.limitWith(s.rateLimits.ReportPerListing, reportListingKey), s.createReport)
	app.Put("/api/v1/nests/:nest_id",
		s.limitWith(s.rateLimits.Registration, sourceKey("registration")), s.updateNest)
	app.Delete("/api/v1/nests/:nest_id",
		s.limitWith(s.rateLimits.Registration, sourceKey("registration")), s.deleteNest)

	app.Get("/api/v1/admin/nests", s.adminLimit(), s.adminAuth(admin.PermissionRead), s.adminListNests)
	app.Patch("/api/v1/admin/nests/:nest_id", s.adminLimit(), s.adminAuth(admin.PermissionAdmin), s.adminModerateNest)
	app.Get("/api/v1/admin/reports", s.adminLimit(), s.adminAuth(admin.PermissionRead), s.adminListReports)
	app.Patch("/api/v1/admin/reports/:report_id", s.adminLimit(), s.adminAuth(admin.PermissionAdmin), s.adminUpdateReport)

	return app
}

type statusResponse struct {
	Status string `json:"status"`
}

func (s *server) healthz(c fiber.Ctx) error {
	c.Set(fiber.HeaderCacheControl, "no-store")
	return c.JSON(statusResponse{Status: "ok"})
}

func (s *server) readyz(c fiber.Ctx) error {
	c.Set(fiber.HeaderCacheControl, "no-store")
	if s.store == nil {
		return NewAPIError(fiber.StatusServiceUnavailable, CodeUnavailable, "The flock is temporarily unavailable.")
	}

	ctx, cancel := context.WithTimeout(c.Context(), s.readyTimeout)
	defer cancel()

	if err := s.store.Ping(ctx); err != nil {
		s.logger.Warn("readiness check failed",
			"request_id", requestIDFromContext(c),
			"error", err,
		)
		return NewAPIError(fiber.StatusServiceUnavailable, CodeUnavailable, "The flock is temporarily unavailable.")
	}
	return c.JSON(statusResponse{Status: "ready"})
}

type softwareInfo struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

type flockInfo struct {
	Name        string        `json:"name"`
	Description *string       `json:"description"`
	PublicURL   string        `json:"public_url"`
	Software    *softwareInfo `json:"software,omitempty"`
}

type apiInfo struct {
	Versions []string `json:"versions"`
	BaseURL  string   `json:"base_url"`
}

type wellKnownLimits struct {
	MaxTags               int `json:"max_tags"`
	HealthCheckIntervalMS int `json:"health_check_interval_ms"`
	ReportMaxLength       int `json:"report_max_length"`
}

type wellKnownDocument struct {
	SpecVersion string          `json:"spec_version"`
	Flock       flockInfo       `json:"flock"`
	API         apiInfo         `json:"api"`
	Features    map[string]bool `json:"features"`
	Limits      wellKnownLimits `json:"limits"`
}

func (s *server) wellKnown(c fiber.Ctx) error {
	var description *string
	if s.description != "" {
		description = &s.description
	}
	c.Set(fiber.HeaderCacheControl, "public, max-age=300")
	return c.JSON(wellKnownDocument{
		SpecVersion: protocol.SpecVersion,
		Flock: flockInfo{
			Name:        s.name,
			Description: description,
			PublicURL:   s.publicURL,
			Software:    &softwareInfo{Name: "huginn-flock", Version: s.version},
		},
		API: apiInfo{
			Versions: []string{APIVersion},
			BaseURL:  s.publicURL + "/api/" + APIVersion,
		},
		Features: map[string]bool{
			"reports":    true,
			"federation": false,
		},
		Limits: wellKnownLimits{
			MaxTags:               maxListingTags,
			HealthCheckIntervalMS: int(s.healthCheckInterval / time.Millisecond),
			ReportMaxLength:       maxReportDetails,
		},
	})
}
