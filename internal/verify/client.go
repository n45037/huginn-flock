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

// Package verify fetches and validates the nest well-known document through an
// SSRF-safe HTTP client. Every outbound fetch of a nest-controlled URL must go
// through this package.
package verify

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/huginn/huginn-flock/internal/nesturl"
)

// Verification failure reasons from the protocol error catalog.
const (
	ReasonFetchFailed      = "fetch_failed"
	ReasonSchemaInvalid    = "schema_invalid"
	ReasonIdentityMismatch = "identity_mismatch"
)

const (
	// DefaultTimeout bounds one complete fetch, including redirects and body.
	DefaultTimeout = 5 * time.Second
	// MaxDocumentBytes is the well-known document size limit.
	MaxDocumentBytes = 64 << 10
	// DefaultMaxRedirects is the protocol redirect cap.
	DefaultMaxRedirects = 2
)

var (
	specVersionPattern    = regexp.MustCompile(`^\d+\.\d+\.\d+(?:-[0-9A-Za-z.-]+)?$`)
	nestIDPattern         = regexp.MustCompile(`^nst_[0-9A-HJKMNP-TV-Z]{26}$`)
	publicKeyPattern      = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)
	apiVersionPattern     = regexp.MustCompile(`^v[1-9]\d*$`)
	gatewayVersionPattern = regexp.MustCompile(`^[1-9]\d*$`)
	tagPattern            = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)
	softwareNamePattern   = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*$`)
	softwareVerPattern    = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z.+_-]*$`)
)

// Error carries one of the protocol verification failure reasons.
type Error struct {
	Reason string
	Err    error
}

func (e *Error) Error() string {
	if e.Err == nil {
		return e.Reason
	}
	return e.Reason + ": " + e.Err.Error()
}

func (e *Error) Unwrap() error {
	return e.Err
}

// ReasonOf returns the verification failure reason, or an empty string when err
// did not come from this package.
func ReasonOf(err error) string {
	var verifyErr *Error
	if errors.As(err, &verifyErr) {
		return verifyErr.Reason
	}
	return ""
}

func fail(reason string, format string, args ...any) *Error {
	return &Error{Reason: reason, Err: fmt.Errorf(format, args...)}
}

// Nest is the public summary from the nest well-known document.
type Nest struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Description *string `json:"description"`
	IconURL     *string `json:"icon_url"`
	PublicURL   string  `json:"public_url"`
}

// Software identifies the nest implementation.
type Software struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

// API describes the nest REST surface.
type API struct {
	Versions []string `json:"versions"`
	BaseURL  string   `json:"base_url"`
}

// Gateway describes the nest gateway surface.
type Gateway struct {
	Versions []string `json:"versions"`
	URL      string   `json:"url"`
}

// Limits is the optional public nest limit set.
type Limits struct {
	MessageLength int `json:"message_length"`
	AttachmentMB  int `json:"attachment_mb"`
}

// Document is the validated nest well-known document.
type Document struct {
	SpecVersion string          `json:"spec_version"`
	Nest        Nest            `json:"nest"`
	PublicKey   string          `json:"public_key"`
	Tags        []string        `json:"tags"`
	Software    *Software       `json:"software"`
	API         API             `json:"api"`
	Gateway     Gateway         `json:"gateway"`
	Features    map[string]bool `json:"features"`
	Limits      *Limits         `json:"limits"`
}

// Expectation is the signed identity a well-known document must match.
type Expectation struct {
	NestID    string
	URL       string
	PublicKey string
}

// Resolver resolves hostnames. It matches net.Resolver.LookupNetIP.
type Resolver interface {
	LookupNetIP(ctx context.Context, network, host string) ([]netip.Addr, error)
}

// Options configures a Client. AllowLoopbackHTTP and AllowLoopbackAddresses
// exist for loopback development and tests; production configurations leave
// both false.
type Options struct {
	AllowLoopbackHTTP      bool
	AllowLoopbackAddresses bool
	Timeout                time.Duration
	MaxBytes               int64
	MaxRedirects           int
	Resolver               Resolver
	TLSConfig              *tls.Config
	UserAgent              string
}

// Client fetches and validates nest well-known documents.
type Client struct {
	allowLoopbackHTTP      bool
	allowLoopbackAddresses bool
	timeout                time.Duration
	maxBytes               int64
	maxRedirects           int
	resolver               Resolver
	userAgent              string
	http                   *http.Client
}

// New builds a client with safe defaults for unset options.
func New(opts Options) *Client {
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	maxBytes := opts.MaxBytes
	if maxBytes <= 0 {
		maxBytes = MaxDocumentBytes
	}
	maxRedirects := opts.MaxRedirects
	if maxRedirects < 0 {
		maxRedirects = 0
	} else if maxRedirects == 0 {
		maxRedirects = DefaultMaxRedirects
	}
	resolver := opts.Resolver
	if resolver == nil {
		resolver = net.DefaultResolver
	}
	userAgent := opts.UserAgent
	if userAgent == "" {
		userAgent = "huginn-flock"
	}

	c := &Client{
		allowLoopbackHTTP:      opts.AllowLoopbackHTTP,
		allowLoopbackAddresses: opts.AllowLoopbackAddresses,
		timeout:                timeout,
		maxBytes:               maxBytes,
		maxRedirects:           maxRedirects,
		resolver:               resolver,
		userAgent:              userAgent,
	}

	tlsConfig := &tls.Config{MinVersion: tls.VersionTLS12}
	if opts.TLSConfig != nil {
		tlsConfig = opts.TLSConfig.Clone()
		if tlsConfig.MinVersion == 0 {
			tlsConfig.MinVersion = tls.VersionTLS12
		}
	}

	transport := &http.Transport{
		Proxy:                 nil,
		DialContext:           c.dialContext,
		TLSClientConfig:       tlsConfig,
		TLSHandshakeTimeout:   timeout,
		ResponseHeaderTimeout: timeout,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          4,
		IdleConnTimeout:       30 * time.Second,
	}
	c.http = &http.Client{
		Transport:     transport,
		CheckRedirect: c.checkRedirect,
	}
	return c
}

// Verify fetches the well-known document at canonicalURL and requires its nest
// ID, public key, and public URL to match expect.
func (c *Client) Verify(ctx context.Context, canonicalURL string, expect Expectation) (*Document, error) {
	doc, err := c.Fetch(ctx, canonicalURL)
	if err != nil {
		return nil, err
	}

	if doc.Nest.ID != expect.NestID {
		return nil, fail(ReasonIdentityMismatch, "well-known nest.id %q does not match %q", doc.Nest.ID, expect.NestID)
	}
	if expect.PublicKey != "" && doc.PublicKey != expect.PublicKey {
		return nil, fail(ReasonIdentityMismatch, "well-known public_key does not match the signed key")
	}
	wantURL := expect.URL
	if wantURL == "" {
		wantURL = canonicalURL
	}
	docURL, err := nesturl.Canonical(doc.Nest.PublicURL, c.allowLoopbackHTTP)
	if err != nil {
		return nil, fail(ReasonIdentityMismatch, "well-known nest.public_url is not canonical: %v", err)
	}
	if docURL != wantURL {
		return nil, fail(ReasonIdentityMismatch, "well-known nest.public_url %q does not match %q", docURL, wantURL)
	}
	return doc, nil
}

// Fetch retrieves and schema-validates the well-known document. It does not
// compare the document with a signed action; use Verify for that.
func (c *Client) Fetch(ctx context.Context, canonicalURL string) (*Document, error) {
	canonical, err := nesturl.Canonical(canonicalURL, c.allowLoopbackHTTP)
	if err != nil {
		return nil, fail(ReasonFetchFailed, "invalid nest URL: %v", err)
	}
	target, err := url.JoinPath(canonical, ".well-known", "huginn")
	if err != nil {
		return nil, fail(ReasonFetchFailed, "build well-known URL: %v", err)
	}
	targetURL, err := url.Parse(target)
	if err != nil {
		return nil, fail(ReasonFetchFailed, "parse well-known URL: %v", err)
	}
	if err := c.validateTarget(ctx, targetURL); err != nil {
		return nil, fail(ReasonFetchFailed, "%v", err)
	}

	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, fail(ReasonFetchFailed, "build request: %v", err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", c.userAgent)

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fail(ReasonFetchFailed, "fetch well-known document: %v", err)
	}
	defer func() {
		_ = resp.Body.Close()
	}()

	if resp.StatusCode != http.StatusOK {
		return nil, fail(ReasonFetchFailed, "well-known document returned status %d", resp.StatusCode)
	}

	mediaType, _, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if err != nil || (mediaType != "application/json" && !strings.HasSuffix(mediaType, "+json")) {
		return nil, fail(ReasonSchemaInvalid, "well-known document must use a JSON content type")
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, c.maxBytes+1))
	if err != nil {
		return nil, fail(ReasonFetchFailed, "read well-known document: %v", err)
	}
	if int64(len(body)) > c.maxBytes {
		return nil, fail(ReasonSchemaInvalid, "well-known document exceeds %d bytes", c.maxBytes)
	}

	var doc Document
	if err := json.Unmarshal(body, &doc); err != nil {
		return nil, fail(ReasonSchemaInvalid, "well-known document is not valid JSON: %v", err)
	}
	if err := validateDocument(&doc); err != nil {
		return nil, fail(ReasonSchemaInvalid, "%v", err)
	}
	return &doc, nil
}

func (c *Client) checkRedirect(req *http.Request, via []*http.Request) error {
	if len(via) > c.maxRedirects {
		return fmt.Errorf("well-known fetch exceeds %d redirects", c.maxRedirects)
	}
	return c.validateTarget(req.Context(), req.URL)
}

func (c *Client) validateTarget(ctx context.Context, u *url.URL) error {
	if u.User != nil {
		return errors.New("fetch target must not include userinfo")
	}
	if u.Scheme != "https" {
		if u.Scheme != "http" || !c.allowLoopbackHTTP {
			return fmt.Errorf("fetch target scheme %q is not allowed", u.Scheme)
		}
	}
	host := u.Hostname()
	if host == "" {
		return errors.New("fetch target has no host")
	}
	_, err := c.allowedAddresses(ctx, host)
	return err
}

func (c *Client) allowedAddresses(ctx context.Context, host string) ([]netip.Addr, error) {
	var resolved []netip.Addr
	if addr, err := netip.ParseAddr(host); err == nil {
		resolved = []netip.Addr{addr}
	} else {
		addrs, err := c.resolver.LookupNetIP(ctx, "ip", host)
		if err != nil {
			return nil, fmt.Errorf("resolve %q: %w", host, err)
		}
		resolved = addrs
	}

	allowed := make([]netip.Addr, 0, len(resolved))
	for _, addr := range resolved {
		if IsPublicAddress(addr) {
			allowed = append(allowed, addr)
			continue
		}
		if c.allowLoopbackAddresses && addr.Unmap().IsLoopback() {
			allowed = append(allowed, addr)
		}
	}
	if len(allowed) == 0 {
		return nil, fmt.Errorf("host %q resolves only to non-public addresses", host)
	}
	return allowed, nil
}

func (c *Client) dialContext(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, fmt.Errorf("split dial address: %w", err)
	}
	addrs, err := c.allowedAddresses(ctx, host)
	if err != nil {
		return nil, err
	}

	dialer := &net.Dialer{KeepAlive: 30 * time.Second}
	var lastErr error
	for _, addr := range addrs {
		conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(addr.String(), port))
		if err == nil {
			return conn, nil
		}
		lastErr = err
	}
	return nil, fmt.Errorf("connect to %q: %w", host, lastErr)
}

func validateDocument(doc *Document) error {
	if !specVersionPattern.MatchString(doc.SpecVersion) {
		return errors.New("spec_version is invalid")
	}
	if !nestIDPattern.MatchString(doc.Nest.ID) {
		return errors.New("nest.id is invalid")
	}
	if name := strings.TrimSpace(doc.Nest.Name); name == "" || utf8.RuneCountInString(doc.Nest.Name) > 100 {
		return errors.New("nest.name must be 1 to 100 characters")
	}
	if doc.Nest.Description != nil && utf8.RuneCountInString(*doc.Nest.Description) > 2000 {
		return errors.New("nest.description must be at most 2000 characters")
	}
	if doc.Nest.IconURL != nil {
		if err := validatePublicURL(*doc.Nest.IconURL, "http", "https"); err != nil {
			return fmt.Errorf("nest.icon_url: %w", err)
		}
	}
	if err := validatePublicURL(doc.Nest.PublicURL, "http", "https"); err != nil {
		return fmt.Errorf("nest.public_url: %w", err)
	}

	if doc.PublicKey != "" {
		if !publicKeyPattern.MatchString(doc.PublicKey) {
			return errors.New("public_key is invalid")
		}
		key, err := base64.RawURLEncoding.DecodeString(doc.PublicKey)
		if err != nil || len(key) != 32 {
			return errors.New("public_key must be a raw 32-byte Ed25519 key")
		}
	}
	if doc.Features["flock_registration"] && doc.PublicKey == "" {
		return errors.New("public_key is required when features.flock_registration is true")
	}

	if err := validateTags(doc.Tags); err != nil {
		return err
	}
	if err := validateVersions(doc.API.Versions, apiVersionPattern, "api.versions"); err != nil {
		return err
	}
	if err := validatePublicURL(doc.API.BaseURL, "http", "https"); err != nil {
		return fmt.Errorf("api.base_url: %w", err)
	}
	if err := validateVersions(doc.Gateway.Versions, gatewayVersionPattern, "gateway.versions"); err != nil {
		return err
	}
	if err := validatePublicURL(doc.Gateway.URL, "ws", "wss"); err != nil {
		return fmt.Errorf("gateway.url: %w", err)
	}
	if doc.Features == nil {
		return errors.New("features is required")
	}
	if doc.Limits != nil {
		if doc.Limits.MessageLength < 1 || doc.Limits.MessageLength > 100000 {
			return errors.New("limits.message_length must be between 1 and 100000")
		}
		if doc.Limits.AttachmentMB < 1 || doc.Limits.AttachmentMB > 1024 {
			return errors.New("limits.attachment_mb must be between 1 and 1024")
		}
	}
	if doc.Software != nil {
		if !softwareNamePattern.MatchString(doc.Software.Name) || len(doc.Software.Name) > 64 {
			return errors.New("software.name is invalid")
		}
		if !softwareVerPattern.MatchString(doc.Software.Version) || len(doc.Software.Version) > 64 {
			return errors.New("software.version is invalid")
		}
	}
	return nil
}

func validateTags(tags []string) error {
	if len(tags) > 10 {
		return errors.New("tags must contain at most 10 entries")
	}
	seen := make(map[string]struct{}, len(tags))
	for _, tag := range tags {
		if len(tag) < 1 || len(tag) > 32 || !tagPattern.MatchString(tag) {
			return fmt.Errorf("tag %q is invalid", tag)
		}
		if _, ok := seen[tag]; ok {
			return fmt.Errorf("tag %q is duplicated", tag)
		}
		seen[tag] = struct{}{}
	}
	return nil
}

func validateVersions(versions []string, pattern *regexp.Regexp, field string) error {
	if len(versions) == 0 {
		return fmt.Errorf("%s must not be empty", field)
	}
	seen := make(map[string]struct{}, len(versions))
	for _, version := range versions {
		if !pattern.MatchString(version) {
			return fmt.Errorf("%s contains invalid value %q", field, version)
		}
		if _, ok := seen[version]; ok {
			return fmt.Errorf("%s contains duplicate value %q", field, version)
		}
		seen[version] = struct{}{}
	}
	return nil
}

func validatePublicURL(raw string, schemes ...string) error {
	if len(raw) > 2048 {
		return errors.New("url exceeds 2048 characters")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return errors.New("url is not parseable")
	}
	if !u.IsAbs() || u.Host == "" {
		return errors.New("url must be absolute with a host")
	}
	if u.User != nil {
		return errors.New("url must not include userinfo")
	}
	for _, scheme := range schemes {
		if u.Scheme == scheme {
			return nil
		}
	}
	return fmt.Errorf("url scheme %q is not allowed", u.Scheme)
}
