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

package config

import (
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeConfig(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "flock.toml")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	return path
}

func TestLoadDefaults(t *testing.T) {
	t.Setenv("FLOCK_DATABASE_URL", "postgres://flock:flock@localhost:5432/flock?sslmode=disable")

	cfg, err := Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if cfg.Port != 8081 {
		t.Errorf("port = %d, want 8081", cfg.Port)
	}
	if cfg.Address() != "0.0.0.0:8081" {
		t.Errorf("address = %q", cfg.Address())
	}
	if cfg.ShutdownTimeout.Std() != 10*time.Second {
		t.Errorf("shutdown timeout = %s", cfg.ShutdownTimeout.Std())
	}
	if cfg.LogFormat != "text" {
		t.Errorf("log format = %q", cfg.LogFormat)
	}
	if cfg.PublicURL != "http://localhost:8081" {
		t.Errorf("public url = %q", cfg.PublicURL)
	}
	if cfg.HealthCheckInterval.Std() != 5*time.Minute {
		t.Errorf("health check interval = %s", cfg.HealthCheckInterval.Std())
	}
	if cfg.HealthCheckWorkers != 4 {
		t.Errorf("health check workers = %d, want 4", cfg.HealthCheckWorkers)
	}
	if cfg.HealthFailureThreshold != 3 {
		t.Errorf("health failure threshold = %d, want 3", cfg.HealthFailureThreshold)
	}
	if cfg.AllowLoopbackHTTP {
		t.Error("allow_loopback_http must default to false")
	}
	if cfg.MetricsAddress != "" {
		t.Errorf("metrics address = %q, want disabled by default", cfg.MetricsAddress)
	}
	if len(cfg.AdminTokens) != 0 {
		t.Errorf("admin tokens = %d, want none by default", len(cfg.AdminTokens))
	}
	if cfg.RateLimitSearchPerMinute != 120 || cfg.RateLimitRegistrationPerMin != 30 ||
		cfg.RateLimitReportsPerHour != 20 || cfg.RateLimitReportPerListing != 3 ||
		cfg.RateLimitAdminPerMinute != 60 {
		t.Errorf("unexpected default rate limits: %+v", cfg)
	}
}

func TestLoadAdminTokensFromFile(t *testing.T) {
	path := writeConfig(t, `
database_url = "postgres://flock/flock"
report_hash_salt = "a-development-report-salt"
rate_limit_search_per_minute = 60
rate_limit_registration_per_minute = 10
rate_limit_reports_per_hour = 5
rate_limit_report_listing_per_hour = 2
rate_limit_admin_per_minute = 30

[[admin_tokens]]
token = "full-operator-token-0123456789abcdef"
label = "primary"
capabilities = ["admin"]

[[admin_tokens]]
token = "read-only-token-0123456789abcdef"
label = "dashboards"
capabilities = ["read_only"]
`)

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(cfg.AdminTokens) != 2 {
		t.Fatalf("admin tokens = %d, want 2", len(cfg.AdminTokens))
	}
	if cfg.AdminTokens[0].Label != "primary" || cfg.AdminTokens[1].Label != "dashboards" {
		t.Errorf("labels = %q, %q", cfg.AdminTokens[0].Label, cfg.AdminTokens[1].Label)
	}
	if cfg.RateLimitSearchPerMinute != 60 || cfg.RateLimitReportPerListing != 2 {
		t.Errorf("rate limits = %+v", cfg)
	}
	if cfg.ReportHashSalt != "a-development-report-salt" {
		t.Errorf("report salt = %q", cfg.ReportHashSalt)
	}
}

func TestLoadEmptyAdminTokenEnvDisablesAdmin(t *testing.T) {
	t.Setenv("FLOCK_DATABASE_URL", "postgres://flock/flock")
	t.Setenv("FLOCK_ADMIN_TOKEN", "")

	cfg, err := Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(cfg.AdminTokens) != 0 {
		t.Errorf("admin tokens = %d, want none", len(cfg.AdminTokens))
	}
}

func TestLoadAdminTokenEnvReplacesFileTokens(t *testing.T) {
	path := writeConfig(t, `
database_url = "postgres://flock/flock"

[[admin_tokens]]
token = "file-operator-token-0123456789abcdef"
label = "file"
`)
	t.Setenv("FLOCK_ADMIN_TOKEN", "env-operator-token-0123456789abcdef")

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(cfg.AdminTokens) != 1 {
		t.Fatalf("admin tokens = %d, want 1", len(cfg.AdminTokens))
	}
	if cfg.AdminTokens[0].Token != "env-operator-token-0123456789abcdef" {
		t.Errorf("token = %q, want the environment token", cfg.AdminTokens[0].Token)
	}
	if cfg.AdminTokens[0].Label != "env" {
		t.Errorf("label = %q, want env", cfg.AdminTokens[0].Label)
	}
}

func TestLoadFileAndEnvOverride(t *testing.T) {
	path := writeConfig(t, `
env = "test"
host = "127.0.0.1"
port = 9000
name = "File Flock"
database_url = "postgres://file/flock"
db_connect_timeout = "5s"
shutdown_timeout = "3s"
log_level = "debug"
log_format = "json"
`)
	t.Setenv("FLOCK_PORT", "9100")
	t.Setenv("FLOCK_NAME", "Env Flock")
	t.Setenv("FLOCK_LOG_LEVEL", "warn")

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if cfg.Port != 9100 {
		t.Errorf("port = %d, want env override 9100", cfg.Port)
	}
	if cfg.Name != "Env Flock" {
		t.Errorf("name = %q, want env override", cfg.Name)
	}
	if cfg.Env != "test" {
		t.Errorf("env = %q, want file value", cfg.Env)
	}
	if cfg.DBConnectTimeout.Std() != 5*time.Second {
		t.Errorf("db connect timeout = %s", cfg.DBConnectTimeout.Std())
	}
	if cfg.ShutdownTimeout.Std() != 3*time.Second {
		t.Errorf("shutdown timeout = %s", cfg.ShutdownTimeout.Std())
	}
	level, err := ParseLogLevel(cfg.LogLevel)
	if err != nil || level != slog.LevelWarn {
		t.Errorf("log level = %v, %v", level, err)
	}
}

func TestLoadRejectsMissingFile(t *testing.T) {
	if _, err := Load(filepath.Join(t.TempDir(), "missing.toml")); err == nil {
		t.Fatal("expected error for missing config file")
	}
}

func TestLoadRejectsInvalidEnv(t *testing.T) {
	t.Setenv("FLOCK_DATABASE_URL", "postgres://flock/flock")
	t.Setenv("FLOCK_PORT", "not-a-number")

	if _, err := Load(""); err == nil || !strings.Contains(err.Error(), "FLOCK_PORT") {
		t.Fatalf("error = %v, want FLOCK_PORT error", err)
	}
}

func TestLoadRejectsInvalidDuration(t *testing.T) {
	t.Setenv("FLOCK_DATABASE_URL", "postgres://flock/flock")
	t.Setenv("FLOCK_SHUTDOWN_TIMEOUT", "soon")

	if _, err := Load(""); err == nil || !strings.Contains(err.Error(), "FLOCK_SHUTDOWN_TIMEOUT") {
		t.Fatalf("error = %v, want FLOCK_SHUTDOWN_TIMEOUT error", err)
	}
}

func TestLoadRejectsInvalidBool(t *testing.T) {
	t.Setenv("FLOCK_DATABASE_URL", "postgres://flock/flock")
	t.Setenv("FLOCK_ALLOW_LOOPBACK_HTTP", "sometimes")

	if _, err := Load(""); err == nil || !strings.Contains(err.Error(), "FLOCK_ALLOW_LOOPBACK_HTTP") {
		t.Fatalf("error = %v, want FLOCK_ALLOW_LOOPBACK_HTTP error", err)
	}
}

func TestLoadPublicURLAndDescription(t *testing.T) {
	t.Setenv("FLOCK_DATABASE_URL", "postgres://flock/flock")
	t.Setenv("FLOCK_PUBLIC_URL", "https://flock.example.test")
	t.Setenv("FLOCK_DESCRIPTION", "A public directory.")
	t.Setenv("FLOCK_HEALTH_CHECK_INTERVAL", "45s")
	t.Setenv("FLOCK_HEALTH_CHECK_WORKERS", "8")
	t.Setenv("FLOCK_HEALTH_FAILURE_THRESHOLD", "5")
	t.Setenv("FLOCK_ALLOW_LOOPBACK_HTTP", "true")

	cfg, err := Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.PublicURL != "https://flock.example.test" {
		t.Errorf("public url = %q", cfg.PublicURL)
	}
	if cfg.Description != "A public directory." {
		t.Errorf("description = %q", cfg.Description)
	}
	if cfg.HealthCheckInterval.Std() != 45*time.Second {
		t.Errorf("health check interval = %s", cfg.HealthCheckInterval.Std())
	}
	if cfg.HealthCheckWorkers != 8 {
		t.Errorf("health check workers = %d", cfg.HealthCheckWorkers)
	}
	if cfg.HealthFailureThreshold != 5 {
		t.Errorf("health failure threshold = %d", cfg.HealthFailureThreshold)
	}
	if !cfg.AllowLoopbackHTTP {
		t.Error("allow_loopback_http = false, want true")
	}
}

func TestValidate(t *testing.T) {
	valid := Defaults()
	valid.DatabaseURL = "postgres://flock/flock"

	tests := []struct {
		name   string
		mutate func(*Config)
		want   string
	}{
		{
			name:   "missing database url",
			mutate: func(c *Config) { c.DatabaseURL = "" },
			want:   "database_url",
		},
		{
			name:   "invalid port",
			mutate: func(c *Config) { c.Port = 70000 },
			want:   "port",
		},
		{
			name:   "empty name",
			mutate: func(c *Config) { c.Name = "  " },
			want:   "name",
		},
		{
			name:   "invalid log level",
			mutate: func(c *Config) { c.LogLevel = "verbose" },
			want:   "log_level",
		},
		{
			name:   "invalid log format",
			mutate: func(c *Config) { c.LogFormat = "xml" },
			want:   "log_format",
		},
		{
			name:   "non-positive shutdown timeout",
			mutate: func(c *Config) { c.ShutdownTimeout = 0 },
			want:   "shutdown_timeout",
		},
		{
			name:   "metrics address without host",
			mutate: func(c *Config) { c.MetricsAddress = ":9090" },
			want:   "metrics_address",
		},
		{
			name:   "metrics address invalid port",
			mutate: func(c *Config) { c.MetricsAddress = "127.0.0.1:70000" },
			want:   "metrics_address",
		},
		{
			name:   "invalid public url scheme",
			mutate: func(c *Config) { c.PublicURL = "ftp://flock.example.test" },
			want:   "public_url",
		},
		{
			name:   "non-loopback plain http public url",
			mutate: func(c *Config) { c.PublicURL = "http://flock.example.test" },
			want:   "public_url",
		},
		{
			name:   "public url trailing slash",
			mutate: func(c *Config) { c.PublicURL = "https://flock.example.test/" },
			want:   "public_url",
		},
		{
			name:   "loopback http in production",
			mutate: func(c *Config) { c.Env = "production"; c.AllowLoopbackHTTP = true },
			want:   "allow_loopback_http",
		},
		{
			name:   "trust proxy without allowlist",
			mutate: func(c *Config) { c.TrustProxy = true },
			want:   "trust_proxy",
		},
		{
			name:   "trusted proxies without trust proxy",
			mutate: func(c *Config) { c.TrustedProxies = []string{"127.0.0.1"} },
			want:   "trusted_proxies",
		},
		{
			name: "invalid trusted proxy",
			mutate: func(c *Config) {
				c.TrustProxy = true
				c.TrustedProxies = []string{"not-an-ip"}
			},
			want: "trusted_proxies",
		},
		{
			name:   "health check interval too short",
			mutate: func(c *Config) { c.HealthCheckInterval = Duration(time.Millisecond) },
			want:   "health_check_interval",
		},
		{
			name:   "no health check workers",
			mutate: func(c *Config) { c.HealthCheckWorkers = 0 },
			want:   "health_check_workers",
		},
		{
			name:   "too many health check workers",
			mutate: func(c *Config) { c.HealthCheckWorkers = 65 },
			want:   "health_check_workers",
		},
		{
			name:   "zero health failure threshold",
			mutate: func(c *Config) { c.HealthFailureThreshold = 0 },
			want:   "health_failure_threshold",
		},
		{
			name:   "health failure threshold too high",
			mutate: func(c *Config) { c.HealthFailureThreshold = 11 },
			want:   "health_failure_threshold",
		},
		{
			name:   "description too long",
			mutate: func(c *Config) { c.Description = strings.Repeat("x", 2001) },
			want:   "description",
		},
		{
			name: "admin token too short",
			mutate: func(c *Config) {
				c.AdminTokens = []AdminToken{{Token: "short"}}
			},
			want: "admin_tokens[0].token",
		},
		{
			name: "admin token contains whitespace",
			mutate: func(c *Config) {
				c.AdminTokens = []AdminToken{{Token: "operator token with space 0123456789"}}
			},
			want: "printable ASCII",
		},
		{
			name: "unknown admin capability",
			mutate: func(c *Config) {
				c.AdminTokens = []AdminToken{{
					Token:        "operator-token-0123456789abcdef",
					Capabilities: []string{"superuser"},
				}}
			},
			want: "unknown capability",
		},
		{
			name: "only read-only tokens",
			mutate: func(c *Config) {
				c.AdminTokens = []AdminToken{{
					Token:        "operator-token-0123456789abcdef",
					Capabilities: []string{"read_only"},
				}}
			},
			want: "at least one admin token",
		},
		{
			name: "duplicate admin tokens",
			mutate: func(c *Config) {
				c.AdminTokens = []AdminToken{
					{Token: "operator-token-0123456789abcdef"},
					{Token: "operator-token-0123456789abcdef"},
				}
			},
			want: "duplicates",
		},
		{
			name:   "invalid search rate limit",
			mutate: func(c *Config) { c.RateLimitSearchPerMinute = 0 },
			want:   "rate_limit_search_per_minute",
		},
		{
			name:   "invalid admin rate limit",
			mutate: func(c *Config) { c.RateLimitAdminPerMinute = 0 },
			want:   "rate_limit_admin_per_minute",
		},
		{
			name:   "short report hash salt",
			mutate: func(c *Config) { c.ReportHashSalt = "short" },
			want:   "report_hash_salt",
		},
		{
			name:   "production requires report hash salt",
			mutate: func(c *Config) { c.Env = "production" },
			want:   "report_hash_salt",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := valid
			tt.mutate(&cfg)
			err := cfg.Validate()
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("error = %v, want mention of %q", err, tt.want)
			}
		})
	}
}

func TestMetricsAddress(t *testing.T) {
	valid := Defaults()
	valid.DatabaseURL = "postgres://flock/flock"

	for _, address := range []string{"", "127.0.0.1:9090", "localhost:9090", "[::1]:9090", "0.0.0.0:9090"} {
		cfg := valid
		cfg.MetricsAddress = address
		if err := cfg.Validate(); err != nil {
			t.Errorf("metrics address %q: %v", address, err)
		}
	}
}

func TestTrustedProxies(t *testing.T) {
	valid := Defaults()
	valid.DatabaseURL = "postgres://flock/flock"
	valid.TrustProxy = true
	valid.TrustedProxies = []string{"127.0.0.1", "10.0.0.0/8", "::1"}
	if err := valid.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
}
