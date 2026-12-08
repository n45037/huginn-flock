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

// Package config loads flock configuration from an optional TOML file and
// environment overrides.
package config

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
)

// Duration is a time.Duration that decodes from TOML strings such as "30s".
type Duration time.Duration

// UnmarshalText implements encoding.TextUnmarshaler for TOML decoding.
func (d *Duration) UnmarshalText(text []byte) error {
	v, err := time.ParseDuration(string(text))
	if err != nil {
		return fmt.Errorf("invalid duration %q: %w", text, err)
	}
	*d = Duration(v)
	return nil
}

// Std returns the value as a time.Duration.
func (d Duration) Std() time.Duration {
	return time.Duration(d)
}

// AdminToken is one operator-provisioned admin bearer token. The token is
// hashed before it reaches PostgreSQL; the plaintext stays in configuration.
type AdminToken struct {
	Token        string   `toml:"token"`
	Label        string   `toml:"label"`
	Capabilities []string `toml:"capabilities"`
}

// Config is the complete flock configuration.
type Config struct {
	Env                         string       `toml:"env"`
	Host                        string       `toml:"host"`
	Port                        int          `toml:"port"`
	Name                        string       `toml:"name"`
	Description                 string       `toml:"description"`
	PublicURL                   string       `toml:"public_url"`
	DatabaseURL                 string       `toml:"database_url"`
	DBConnectTimeout            Duration     `toml:"db_connect_timeout"`
	DBMaxConns                  int          `toml:"db_max_conns"`
	ShutdownTimeout             Duration     `toml:"shutdown_timeout"`
	ReadTimeout                 Duration     `toml:"read_timeout"`
	WriteTimeout                Duration     `toml:"write_timeout"`
	IdleTimeout                 Duration     `toml:"idle_timeout"`
	MetricsAddress              string       `toml:"metrics_address"`
	HealthCheckInterval         Duration     `toml:"health_check_interval"`
	HealthCheckWorkers          int          `toml:"health_check_workers"`
	HealthFailureThreshold      int          `toml:"health_failure_threshold"`
	AllowLoopbackHTTP           bool         `toml:"allow_loopback_http"`
	TrustProxy                  bool         `toml:"trust_proxy"`
	TrustedProxies              []string     `toml:"trusted_proxies"`
	AdminTokens                 []AdminToken `toml:"admin_tokens"`
	ReportHashSalt              string       `toml:"report_hash_salt"`
	RateLimitSearchPerMinute    int          `toml:"rate_limit_search_per_minute"`
	RateLimitRegistrationPerMin int          `toml:"rate_limit_registration_per_minute"`
	RateLimitReportsPerHour     int          `toml:"rate_limit_reports_per_hour"`
	RateLimitReportPerListing   int          `toml:"rate_limit_report_listing_per_hour"`
	RateLimitAdminPerMinute     int          `toml:"rate_limit_admin_per_minute"`
	LogLevel                    string       `toml:"log_level"`
	LogFormat                   string       `toml:"log_format"`
}

// Defaults returns the baseline configuration used before TOML and environment
// values are applied.
func Defaults() Config {
	return Config{
		Env:                         "development",
		Host:                        "0.0.0.0",
		Port:                        8081,
		Name:                        "Huginn Flock",
		PublicURL:                   "http://localhost:8081",
		DBConnectTimeout:            Duration(30 * time.Second),
		DBMaxConns:                  10,
		ShutdownTimeout:             Duration(10 * time.Second),
		ReadTimeout:                 Duration(10 * time.Second),
		WriteTimeout:                Duration(10 * time.Second),
		IdleTimeout:                 Duration(60 * time.Second),
		HealthCheckInterval:         Duration(5 * time.Minute),
		HealthCheckWorkers:          4,
		HealthFailureThreshold:      3,
		RateLimitSearchPerMinute:    120,
		RateLimitRegistrationPerMin: 30,
		RateLimitReportsPerHour:     20,
		RateLimitReportPerListing:   3,
		RateLimitAdminPerMinute:     60,
		LogLevel:                    "info",
		LogFormat:                   "text",
	}
}

// Load builds a configuration from defaults, an optional TOML file, and
// FLOCK_* environment variables, in that order. An empty path skips the file.
func Load(path string) (Config, error) {
	cfg := Defaults()

	if path != "" {
		if _, err := toml.DecodeFile(path, &cfg); err != nil {
			return Config{}, fmt.Errorf("load config %s: %w", path, err)
		}
	}

	if err := applyEnv(&cfg); err != nil {
		return Config{}, err
	}
	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func applyEnv(cfg *Config) error {
	var errs []error

	setString := func(key string, dst *string) {
		if v, ok := os.LookupEnv(key); ok {
			*dst = v
		}
	}
	setInt := func(key string, dst *int) {
		v, ok := os.LookupEnv(key)
		if !ok {
			return
		}
		n, err := strconv.Atoi(v)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s must be an integer: %w", key, err))
			return
		}
		*dst = n
	}
	setDuration := func(key string, dst *Duration) {
		v, ok := os.LookupEnv(key)
		if !ok {
			return
		}
		d, err := time.ParseDuration(v)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s must be a duration such as 30s: %w", key, err))
			return
		}
		*dst = Duration(d)
	}
	setBool := func(key string, dst *bool) {
		v, ok := os.LookupEnv(key)
		if !ok {
			return
		}
		b, err := strconv.ParseBool(v)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s must be a boolean: %w", key, err))
			return
		}
		*dst = b
	}

	setString("FLOCK_ENV", &cfg.Env)
	setString("FLOCK_HOST", &cfg.Host)
	setInt("FLOCK_PORT", &cfg.Port)
	setString("FLOCK_NAME", &cfg.Name)
	setString("FLOCK_DESCRIPTION", &cfg.Description)
	setString("FLOCK_PUBLIC_URL", &cfg.PublicURL)
	setString("FLOCK_DATABASE_URL", &cfg.DatabaseURL)
	setDuration("FLOCK_DB_CONNECT_TIMEOUT", &cfg.DBConnectTimeout)
	setInt("FLOCK_DB_MAX_CONNS", &cfg.DBMaxConns)
	setDuration("FLOCK_SHUTDOWN_TIMEOUT", &cfg.ShutdownTimeout)
	setDuration("FLOCK_READ_TIMEOUT", &cfg.ReadTimeout)
	setDuration("FLOCK_WRITE_TIMEOUT", &cfg.WriteTimeout)
	setDuration("FLOCK_IDLE_TIMEOUT", &cfg.IdleTimeout)
	setString("FLOCK_METRICS_ADDRESS", &cfg.MetricsAddress)
	setDuration("FLOCK_HEALTH_CHECK_INTERVAL", &cfg.HealthCheckInterval)
	setInt("FLOCK_HEALTH_CHECK_WORKERS", &cfg.HealthCheckWorkers)
	setInt("FLOCK_HEALTH_FAILURE_THRESHOLD", &cfg.HealthFailureThreshold)
	setBool("FLOCK_ALLOW_LOOPBACK_HTTP", &cfg.AllowLoopbackHTTP)
	setBool("FLOCK_TRUST_PROXY", &cfg.TrustProxy)
	if v, ok := os.LookupEnv("FLOCK_TRUSTED_PROXIES"); ok {
		cfg.TrustedProxies = nil
		for _, value := range strings.Split(v, ",") {
			if value = strings.TrimSpace(value); value != "" {
				cfg.TrustedProxies = append(cfg.TrustedProxies, value)
			}
		}
	}
	setString("FLOCK_REPORT_HASH_SALT", &cfg.ReportHashSalt)
	setInt("FLOCK_RATE_LIMIT_SEARCH_PER_MINUTE", &cfg.RateLimitSearchPerMinute)
	setInt("FLOCK_RATE_LIMIT_REGISTRATION_PER_MINUTE", &cfg.RateLimitRegistrationPerMin)
	setInt("FLOCK_RATE_LIMIT_REPORTS_PER_HOUR", &cfg.RateLimitReportsPerHour)
	setInt("FLOCK_RATE_LIMIT_REPORT_LISTING_PER_HOUR", &cfg.RateLimitReportPerListing)
	setInt("FLOCK_RATE_LIMIT_ADMIN_PER_MINUTE", &cfg.RateLimitAdminPerMinute)
	setString("FLOCK_LOG_LEVEL", &cfg.LogLevel)
	setString("FLOCK_LOG_FORMAT", &cfg.LogFormat)

	// A single environment token replaces file-configured tokens. An explicitly
	// empty value disables the admin API, matching container provisioning.
	if v, ok := os.LookupEnv("FLOCK_ADMIN_TOKEN"); ok {
		if strings.TrimSpace(v) == "" {
			cfg.AdminTokens = nil
		} else {
			cfg.AdminTokens = []AdminToken{{
				Token:        v,
				Label:        "env",
				Capabilities: []string{"admin"},
			}}
		}
	}

	return errors.Join(errs...)
}

// Validate rejects configurations the server cannot safely run with.
func (c Config) Validate() error {
	var errs []error

	if c.Port < 1 || c.Port > 65535 {
		errs = append(errs, fmt.Errorf("port must be between 1 and 65535, got %d", c.Port))
	}
	if strings.TrimSpace(c.Name) == "" {
		errs = append(errs, errors.New("name must not be empty"))
	}
	if len(c.Name) > 100 {
		errs = append(errs, errors.New("name must be at most 100 characters"))
	}
	if len(c.Description) > 2000 {
		errs = append(errs, errors.New("description must be at most 2000 characters"))
	}
	if err := validatePublicURL(c.PublicURL); err != nil {
		errs = append(errs, err)
	}
	if c.Env == "production" && strings.HasPrefix(c.PublicURL, "http://") {
		errs = append(errs, errors.New("public_url must use https in production"))
	}
	if c.HealthCheckInterval < Duration(time.Second) || c.HealthCheckInterval > Duration(24*time.Hour) {
		errs = append(errs, errors.New("health_check_interval must be between 1s and 24h"))
	}
	if c.HealthCheckWorkers < 1 || c.HealthCheckWorkers > 64 {
		errs = append(errs, errors.New("health_check_workers must be between 1 and 64"))
	}
	if c.HealthFailureThreshold < 1 || c.HealthFailureThreshold > 10 {
		errs = append(errs, errors.New("health_failure_threshold must be between 1 and 10"))
	}
	if c.AllowLoopbackHTTP && c.Env == "production" {
		errs = append(errs, errors.New("allow_loopback_http must not be enabled in production"))
	}
	if err := validateTrustedProxies(c.TrustProxy, c.TrustedProxies); err != nil {
		errs = append(errs, err)
	}
	if err := validateAdminTokens(c.AdminTokens); err != nil {
		errs = append(errs, err)
	}
	if c.ReportHashSalt != "" && (len(c.ReportHashSalt) < 16 || len(c.ReportHashSalt) > 512) {
		errs = append(errs, errors.New("report_hash_salt must be between 16 and 512 characters"))
	}
	if c.Env == "production" && c.ReportHashSalt == "" {
		errs = append(errs, errors.New("report_hash_salt must be set in production"))
	}
	rateLimits := []struct {
		name  string
		value int
	}{
		{"rate_limit_search_per_minute", c.RateLimitSearchPerMinute},
		{"rate_limit_registration_per_minute", c.RateLimitRegistrationPerMin},
		{"rate_limit_reports_per_hour", c.RateLimitReportsPerHour},
		{"rate_limit_report_listing_per_hour", c.RateLimitReportPerListing},
		{"rate_limit_admin_per_minute", c.RateLimitAdminPerMinute},
	}
	for _, limit := range rateLimits {
		if limit.value < 1 || limit.value > 1_000_000 {
			errs = append(errs, fmt.Errorf("%s must be between 1 and 1000000, got %d", limit.name, limit.value))
		}
	}
	if strings.TrimSpace(c.DatabaseURL) == "" {
		errs = append(errs, errors.New("database_url must be set (FLOCK_DATABASE_URL)"))
	}
	if c.DBConnectTimeout <= 0 {
		errs = append(errs, errors.New("db_connect_timeout must be positive"))
	}
	if c.DBMaxConns < 1 {
		errs = append(errs, errors.New("db_max_conns must be at least 1"))
	}
	if c.ShutdownTimeout <= 0 {
		errs = append(errs, errors.New("shutdown_timeout must be positive"))
	}
	if c.ReadTimeout < 0 || c.WriteTimeout < 0 || c.IdleTimeout < 0 {
		errs = append(errs, errors.New("read, write, and idle timeouts must not be negative"))
	}
	if err := validateMetricsAddress(c.MetricsAddress); err != nil {
		errs = append(errs, err)
	}
	if _, err := ParseLogLevel(c.LogLevel); err != nil {
		errs = append(errs, err)
	}
	switch c.LogFormat {
	case "text", "json":
	default:
		errs = append(errs, fmt.Errorf("log_format must be text or json, got %q", c.LogFormat))
	}

	return errors.Join(errs...)
}

func validateAdminTokens(tokens []AdminToken) error {
	var errs []error
	if len(tokens) == 0 {
		return nil
	}

	seen := make(map[string]bool, len(tokens))
	hasFullAdmin := false
	for i, token := range tokens {
		name := fmt.Sprintf("admin_tokens[%d]", i)
		if len(token.Token) < 32 || len(token.Token) > 512 {
			errs = append(errs, fmt.Errorf("%s.token must be between 32 and 512 characters", name))
		}
		for j := 0; j < len(token.Token); j++ {
			if token.Token[j] < 0x21 || token.Token[j] > 0x7e {
				errs = append(errs, fmt.Errorf("%s.token must be printable ASCII without spaces", name))
				break
			}
		}
		if seen[token.Token] {
			errs = append(errs, fmt.Errorf("%s.token duplicates another admin token", name))
		}
		seen[token.Token] = true
		if len(token.Label) > 100 {
			errs = append(errs, fmt.Errorf("%s.label must be at most 100 characters", name))
		}

		capabilities := token.Capabilities
		if len(capabilities) == 0 {
			capabilities = []string{"admin"}
		}
		seenCapabilities := make(map[string]bool, len(capabilities))
		for _, capability := range capabilities {
			switch capability {
			case "admin":
				hasFullAdmin = true
			case "read_only":
			default:
				errs = append(errs, fmt.Errorf("%s.capabilities contains unknown capability %q", name, capability))
			}
			if seenCapabilities[capability] {
				errs = append(errs, fmt.Errorf("%s.capabilities must be unique", name))
			}
			seenCapabilities[capability] = true
		}
	}
	if !hasFullAdmin {
		errs = append(errs, errors.New("at least one admin token must have the admin capability"))
	}
	return errors.Join(errs...)
}

// validateTrustedProxies requires an explicit allowlist when proxy-header
// trust is enabled and accepts only IP addresses or CIDR ranges.
func validateTrustedProxies(trustProxy bool, proxies []string) error {
	if !trustProxy {
		if len(proxies) != 0 {
			return errors.New("trusted_proxies requires trust_proxy to be enabled")
		}
		return nil
	}
	if len(proxies) == 0 {
		return errors.New("trust_proxy requires at least one trusted proxy IP or CIDR")
	}
	for _, proxy := range proxies {
		if net.ParseIP(proxy) != nil {
			continue
		}
		if _, _, err := net.ParseCIDR(proxy); err == nil {
			continue
		}
		return fmt.Errorf("trusted_proxies contains %q, want an IP address or CIDR", proxy)
	}
	return nil
}

// validateMetricsAddress accepts an empty value (metrics disabled) or a
// host:port. Metrics are operational data; bind a private interface or
// firewall the listener. An empty host (":9090") is rejected because it is
// ambiguous.
func validateMetricsAddress(value string) error {
	if value == "" {
		return nil
	}
	host, port, err := net.SplitHostPort(value)
	if err != nil {
		return fmt.Errorf("metrics_address must be host:port: %w", err)
	}
	if host == "" {
		return errors.New("metrics_address must include a host")
	}
	number, err := strconv.Atoi(port)
	if err != nil || number < 1 || number > 65535 {
		return fmt.Errorf("metrics_address port must be between 1 and 65535")
	}
	return nil
}

// validatePublicURL requires the canonical flock base URL used in the
// well-known document. Plain HTTP is limited to loopback development hosts.
func validatePublicURL(value string) error {
	u, err := url.Parse(value)
	if err != nil {
		return fmt.Errorf("public_url is invalid: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return errors.New("public_url must be an absolute http or https URL")
	}
	if u.Host == "" {
		return errors.New("public_url must include a host")
	}
	if u.User != nil {
		return errors.New("public_url must not include userinfo")
	}
	if u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return errors.New("public_url must not include a query or fragment")
	}
	if u.Path != "" && strings.HasSuffix(u.Path, "/") {
		return errors.New("public_url must not end with a trailing slash")
	}
	if u.Scheme == "http" && !isLoopbackHost(u.Hostname()) {
		return errors.New("public_url must use https unless the host is loopback")
	}
	return nil
}

func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// Address returns the host:port the server binds to.
func (c Config) Address() string {
	return fmt.Sprintf("%s:%d", c.Host, c.Port)
}
