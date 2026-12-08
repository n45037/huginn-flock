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

package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gofiber/fiber/v3"

	"github.com/huginn/huginn-flock/internal/admin"
	"github.com/huginn/huginn-flock/internal/config"
	"github.com/huginn/huginn-flock/internal/health"
	flockhttp "github.com/huginn/huginn-flock/internal/http"
	"github.com/huginn/huginn-flock/internal/logging"
	"github.com/huginn/huginn-flock/internal/metrics"
	"github.com/huginn/huginn-flock/internal/ratelimit"
	"github.com/huginn/huginn-flock/internal/registry"
	"github.com/huginn/huginn-flock/internal/search"
	"github.com/huginn/huginn-flock/internal/store"
	"github.com/huginn/huginn-flock/internal/verify"
	"github.com/huginn/huginn-flock/migrations"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	fs := flag.NewFlagSet("flock", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	if err := fs.Parse(args); err != nil {
		return 2
	}

	rest := fs.Args()
	command := "serve"
	if len(rest) > 0 {
		command = rest[0]
		if len(rest) > 1 {
			fmt.Fprintf(os.Stderr, "flock: unexpected arguments: %v\n", rest[1:])
			return 2
		}
	}

	if command == "version" {
		if _, err := fmt.Fprintln(os.Stdout, version); err != nil {
			return 1
		}
		return 0
	}
	if command != "serve" && command != "migrate" {
		fmt.Fprintf(os.Stderr, "flock: unknown command %q (supported: serve, migrate, version)\n", command)
		return 2
	}

	cfg, err := config.Load(os.Getenv("FLOCK_CONFIG"))
	if err != nil {
		fmt.Fprintf(os.Stderr, "flock: %v\n", err)
		return 1
	}

	level, err := config.ParseLogLevel(cfg.LogLevel)
	if err != nil {
		fmt.Fprintf(os.Stderr, "flock: %v\n", err)
		return 1
	}
	logger := logging.New(level, cfg.LogFormat)

	if command == "migrate" {
		return migrate(cfg, logger)
	}
	return serve(cfg, logger)
}

func serve(cfg config.Config, logger *slog.Logger) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	db, err := store.Open(ctx, cfg.DatabaseURL, cfg.DBMaxConns, cfg.DBConnectTimeout.Std(), logger)
	if err != nil {
		logger.Error("database unavailable", "error", err)
		return 1
	}
	defer db.Close()

	verifier := verify.New(verify.Options{
		AllowLoopbackHTTP:      cfg.AllowLoopbackHTTP,
		AllowLoopbackAddresses: cfg.AllowLoopbackHTTP,
		UserAgent:              "huginn-flock/" + version,
	})
	registryService := registry.New(registry.Options{
		Store:             db,
		Verifier:          verifier,
		AllowLoopbackHTTP: cfg.AllowLoopbackHTTP,
	})
	healthChecker := health.New(health.Options{
		Store:            db,
		Verifier:         verifier,
		Logger:           logger,
		Interval:         cfg.HealthCheckInterval.Std(),
		FailureThreshold: cfg.HealthFailureThreshold,
		Workers:          cfg.HealthCheckWorkers,
	})
	searchService := search.New(search.Options{Store: db})
	var collector *metrics.Metrics
	if cfg.MetricsAddress != "" {
		collector = metrics.New(version)
	}
	rateLimits := flockhttp.RateLimits{
		Search:           ratelimit.New(cfg.RateLimitSearchPerMinute, time.Minute),
		Registration:     ratelimit.New(cfg.RateLimitRegistrationPerMin, time.Minute),
		Reports:          ratelimit.New(cfg.RateLimitReportsPerHour, time.Hour),
		ReportPerListing: ratelimit.New(cfg.RateLimitReportPerListing, time.Hour),
		Admin:            ratelimit.New(cfg.RateLimitAdminPerMinute, time.Minute),
	}
	reportSalt := cfg.ReportHashSalt
	if reportSalt == "" {
		rawSalt := make([]byte, 32)
		if _, err := rand.Read(rawSalt); err != nil {
			logger.Error("generate report hash salt", "error", err)
			return 1
		}
		reportSalt = base64.RawURLEncoding.EncodeToString(rawSalt)
		logger.Warn("report_hash_salt is not configured; using an ephemeral salt for this process")
	}
	adminService, err := admin.New(admin.Options{
		Store:          db,
		ReportHashSalt: []byte(reportSalt),
	})
	if err != nil {
		logger.Error("admin service initialization failed", "error", err)
		return 1
	}
	adminTokens := make([]admin.TokenConfig, len(cfg.AdminTokens))
	for i, token := range cfg.AdminTokens {
		adminTokens[i] = admin.TokenConfig{
			Token:        token.Token,
			Label:        token.Label,
			Capabilities: token.Capabilities,
		}
	}
	if err := adminService.Provision(ctx, adminTokens); err != nil {
		logger.Error("admin token provisioning failed", "error", err)
		return 1
	}
	if len(adminTokens) == 0 {
		logger.Warn("admin API disabled: no admin tokens configured")
	}
	healthDone := make(chan struct{})
	go func() {
		defer close(healthDone)
		healthChecker.Run(ctx)
	}()
	if collector != nil {
		go updateHealthMetrics(ctx, collector, healthChecker)
	}

	app := flockhttp.New(flockhttp.Options{
		Name:                cfg.Name,
		Description:         cfg.Description,
		PublicURL:           cfg.PublicURL,
		Version:             version,
		Logger:              logger,
		Store:               db,
		Registry:            registryService,
		Search:              searchService,
		Admin:               adminService,
		RateLimits:          rateLimits,
		Metrics:             collector,
		TrustProxy:          cfg.TrustProxy,
		TrustedProxies:      cfg.TrustedProxies,
		HealthCheckInterval: cfg.HealthCheckInterval.Std(),
		ReadTimeout:         cfg.ReadTimeout.Std(),
		WriteTimeout:        cfg.WriteTimeout.Std(),
		IdleTimeout:         cfg.IdleTimeout.Std(),
	})

	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", cfg.Address())
	if err != nil {
		logger.Error("listen failed", "addr", cfg.Address(), "error", err)
		return 1
	}

	if collector != nil {
		metricsListener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", cfg.MetricsAddress)
		if err != nil {
			logger.Error("metrics listen failed", "addr", cfg.MetricsAddress, "error", err)
			return 1
		}
		metricsServer := &http.Server{
			Handler:           collector.Handler(),
			ReadHeaderTimeout: 5 * time.Second,
		}
		go func() {
			if err := metricsServer.Serve(metricsListener); err != nil && !errors.Is(err, http.ErrServerClosed) {
				logger.Error("metrics server stopped with error", "error", err)
			}
		}()
		go func() {
			<-ctx.Done()
			shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if err := metricsServer.Shutdown(shutdownCtx); err != nil {
				logger.Warn("metrics server shutdown failed", "error", err)
			}
		}()
		logger.Info("metrics listening", "addr", metricsListener.Addr().String())
	}

	go func() {
		<-ctx.Done()
		logger.Info("shutdown requested")
	}()

	logger.Info("flock starting",
		"addr", ln.Addr().String(),
		"env", cfg.Env,
		"api_version", flockhttp.APIVersion,
		"version", version,
	)

	err = app.Listener(ln, fiber.ListenConfig{
		GracefulContext:       ctx,
		ShutdownTimeout:       cfg.ShutdownTimeout.Std(),
		DisableStartupMessage: true,
	})
	stop()
	<-healthDone
	if err != nil && !errors.Is(err, context.Canceled) {
		logger.Error("server stopped with error", "error", err)
		return 1
	}

	logger.Info("flock stopped")
	return 0
}

func updateHealthMetrics(ctx context.Context, collector *metrics.Metrics, checker *health.Service) {
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		snapshot := checker.Stats()
		collector.SetHealth(metrics.HealthSnapshot{
			Cycles:            snapshot.Cycles,
			CycleErrors:       snapshot.CycleErrors,
			Claimed:           snapshot.Claimed,
			Checks:            snapshot.Checks,
			Successes:         snapshot.Successes,
			Failures:          snapshot.Failures,
			MarkedUnreachable: snapshot.MarkedUnreachable,
			RestoredListed:    snapshot.RestoredListed,
			AverageLatencyMS:  snapshot.AverageLatencyMS,
			MaxLatencyMS:      snapshot.MaxLatencyMS,
			QueueDepth:        snapshot.QueueDepth,
		})
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func migrate(cfg config.Config, logger *slog.Logger) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	db, err := store.Open(ctx, cfg.DatabaseURL, cfg.DBMaxConns, cfg.DBConnectTimeout.Std(), logger)
	if err != nil {
		logger.Error("database unavailable", "error", err)
		return 1
	}
	defer db.Close()

	applied, err := store.Migrate(ctx, db.Pool(), migrations.FS, logger)
	if err != nil {
		logger.Error("migration failed", "error", err)
		return 1
	}

	logger.Info("migrations complete", "applied", applied)
	return 0
}
