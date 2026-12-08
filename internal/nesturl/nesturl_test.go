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

package nesturl

import (
	"strings"
	"testing"
)

func TestCanonicalAccepts(t *testing.T) {
	tests := []struct {
		name              string
		raw               string
		allowLoopbackHTTP bool
	}{
		{name: "root https", raw: "https://nest.example.test"},
		{name: "subpath", raw: "https://nest.example.test/community"},
		{name: "non-default port", raw: "https://nest.example.test:8443"},
		{name: "ipv4 literal", raw: "https://198.51.100.10"},
		{name: "ipv6 literal", raw: "https://[2001:db8::10]"},
		{name: "punycode", raw: "https://xn--bcher-kva.example"},
		{name: "loopback https", raw: "https://localhost:8443"},
		{name: "loopback http disabled", raw: "http://localhost:8080", allowLoopbackHTTP: true},
		{name: "loopback ipv4 http", raw: "http://127.0.0.1:8080", allowLoopbackHTTP: true},
		{name: "loopback ipv6 http", raw: "http://[::1]:8080", allowLoopbackHTTP: true},
		{name: "encoded path segment", raw: "https://nest.example.test/a%20b"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Canonical(tt.raw, tt.allowLoopbackHTTP)
			if err != nil {
				t.Fatalf("Canonical(%q): %v", tt.raw, err)
			}
			if got != tt.raw {
				t.Errorf("Canonical(%q) = %q, want unchanged input", tt.raw, got)
			}
		})
	}
}

func TestCanonicalRejects(t *testing.T) {
	tests := []struct {
		name              string
		raw               string
		allowLoopbackHTTP bool
	}{
		{name: "empty", raw: ""},
		{name: "relative", raw: "/nest"},
		{name: "scheme relative", raw: "//nest.example.test"},
		{name: "ftp", raw: "ftp://nest.example.test"},
		{name: "uppercase scheme", raw: "HTTPS://nest.example.test"},
		{name: "uppercase host", raw: "https://Nest.Example.Test"},
		{name: "userinfo", raw: "https://user:pass@nest.example.test"},
		{name: "query", raw: "https://nest.example.test?x=1"},
		{name: "empty query", raw: "https://nest.example.test?"},
		{name: "fragment", raw: "https://nest.example.test#top"},
		{name: "trailing slash", raw: "https://nest.example.test/"},
		{name: "nested trailing slash", raw: "https://nest.example.test/nest/"},
		{name: "dot segment", raw: "https://nest.example.test/a/./b"},
		{name: "dot dot segment", raw: "https://nest.example.test/a/../b"},
		{name: "encoded dot segment", raw: "https://nest.example.test/a/%2e%2e/b"},
		{name: "backslash", raw: "https://nest.example.test/a%5Cb"},
		{name: "default https port", raw: "https://nest.example.test:443"},
		{name: "default http port", raw: "http://localhost:80", allowLoopbackHTTP: true},
		{name: "empty port", raw: "https://nest.example.test:"},
		{name: "port out of range", raw: "https://nest.example.test:70000"},
		{name: "host underscore", raw: "https://nest_example.test"},
		{name: "host label hyphen", raw: "https://-nest.example.test"},
		{name: "trailing dot host", raw: "https://nest.example.test."},
		{name: "unicode host", raw: "https://bücher.example"},
		{name: "ipv6 zone", raw: "https://[fe80::1%25eth0]"},
		{name: "plain http public", raw: "http://nest.example.test", allowLoopbackHTTP: true},
		{name: "plain http without policy", raw: "http://127.0.0.1:8080"},
		{name: "space", raw: "https://nest.example.test/a b"},
		{name: "control", raw: "https://nest.example.test/\x01"},
		{name: "too long", raw: "https://nest.example.test/" + strings.Repeat("a", MaxLength)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := Canonical(tt.raw, tt.allowLoopbackHTTP); err == nil {
				t.Fatalf("Canonical(%q) accepted, want error", tt.raw)
			}
		})
	}
}
