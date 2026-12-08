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

// Package nesturl validates the canonical nest URL defined by the flock
// protocol. It never rewrites a URL: the signature covers the exact submitted
// bytes, so non-canonical input is rejected instead of normalized.
package nesturl

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"strings"
)

// MaxLength is the canonical URL length limit in bytes.
const MaxLength = 2048

// Canonical validates raw against the protocol canonical URL rules and returns
// it unchanged. Plain HTTP is accepted only for loopback hosts and only when
// allowLoopbackHTTP is set.
func Canonical(raw string, allowLoopbackHTTP bool) (string, error) {
	if raw == "" {
		return "", errors.New("url is required")
	}
	if len(raw) > MaxLength {
		return "", fmt.Errorf("url exceeds %d characters", MaxLength)
	}
	if strings.ContainsAny(raw, " \t\r\n") {
		return "", errors.New("url must not contain whitespace")
	}
	for i := 0; i < len(raw); i++ {
		if raw[i] < 0x20 || raw[i] == 0x7f {
			return "", errors.New("url must not contain control characters")
		}
	}

	u, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("url is not parseable: %w", err)
	}
	if !u.IsAbs() || u.Opaque != "" || u.Host == "" {
		return "", errors.New("url must be absolute with a host")
	}
	if u.Scheme != "https" && u.Scheme != "http" {
		return "", errors.New("url scheme must be https")
	}
	// net/url lowercases the scheme during parsing, so compare the raw prefix.
	rawScheme, _, ok := strings.Cut(raw, ":")
	if !ok || rawScheme != strings.ToLower(rawScheme) {
		return "", errors.New("url scheme must be lowercase")
	}
	if u.Host != strings.ToLower(u.Host) {
		return "", errors.New("url host must be lowercase")
	}
	if u.User != nil {
		return "", errors.New("url must not include userinfo")
	}
	if u.RawQuery != "" || u.ForceQuery {
		return "", errors.New("url must not include a query")
	}
	if u.Fragment != "" || u.RawFragment != "" {
		return "", errors.New("url must not include a fragment")
	}

	host := u.Hostname()
	if host == "" {
		return "", errors.New("url must include a host")
	}
	if strings.Contains(host, "%") {
		return "", errors.New("url host must not include a zone or escape")
	}
	if !validHost(host) {
		return "", errors.New("url host must be an ASCII hostname or IP literal")
	}

	port := u.Port()
	if port == "" {
		if strings.HasSuffix(u.Host, ":") {
			return "", errors.New("url has an empty port")
		}
	} else {
		if (u.Scheme == "https" && port == "443") || (u.Scheme == "http" && port == "80") {
			return "", errors.New("url must not include the default port")
		}
		if !validPort(port) {
			return "", errors.New("url port must be between 1 and 65535")
		}
	}

	if u.Scheme == "http" {
		if !allowLoopbackHTTP {
			return "", errors.New("url must use https outside loopback development")
		}
		if !isLoopbackHost(host) {
			return "", errors.New("plain http is allowed only for loopback hosts")
		}
	}

	path := u.Path
	if path != "" {
		if !strings.HasPrefix(path, "/") {
			return "", errors.New("url path must be absolute")
		}
		if strings.HasSuffix(path, "/") {
			return "", errors.New("url must not have a trailing slash")
		}
		if strings.Contains(path, "\\") {
			return "", errors.New("url path must not contain a backslash")
		}
		if hasDotSegment(u.EscapedPath()) {
			return "", errors.New("url must not contain dot segments")
		}
	}

	return raw, nil
}

func validHost(host string) bool {
	if addr, err := netip.ParseAddr(host); err == nil {
		return addr.IsValid()
	}
	if len(host) > 253 || strings.HasSuffix(host, ".") {
		return false
	}
	for _, label := range strings.Split(host, ".") {
		if len(label) == 0 || len(label) > 63 {
			return false
		}
		if label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for i := 0; i < len(label); i++ {
			c := label[i]
			if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-' {
				continue
			}
			return false
		}
	}
	return true
}

func validPort(port string) bool {
	if len(port) == 0 || len(port) > 5 {
		return false
	}
	value := 0
	for i := 0; i < len(port); i++ {
		c := port[i]
		if c < '0' || c > '9' {
			return false
		}
		value = value*10 + int(c-'0')
	}
	return value >= 1 && value <= 65535
}

func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	addr, err := netip.ParseAddr(host)
	return err == nil && addr.IsLoopback()
}

func hasDotSegment(escapedPath string) bool {
	for _, segment := range strings.Split(escapedPath, "/") {
		decoded, err := url.PathUnescape(segment)
		if err != nil {
			return true
		}
		if decoded == "." || decoded == ".." {
			return true
		}
	}
	return false
}
