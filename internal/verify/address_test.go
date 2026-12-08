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

package verify

import (
	"net/netip"
	"testing"
)

func TestIsPublicAddress(t *testing.T) {
	tests := []struct {
		addr string
		want bool
	}{
		{addr: "8.8.8.8", want: true},
		{addr: "1.1.1.1", want: true},
		{addr: "2606:4700:4700::1111", want: true},
		{addr: "::ffff:8.8.8.8", want: true},

		{addr: "10.0.0.1", want: false},
		{addr: "172.16.1.1", want: false},
		{addr: "192.168.1.1", want: false},
		{addr: "127.0.0.1", want: false},
		{addr: "127.1.2.3", want: false},
		{addr: "169.254.169.254", want: false},
		{addr: "0.0.0.0", want: false},
		{addr: "100.64.0.1", want: false},
		{addr: "192.0.2.1", want: false},
		{addr: "198.51.100.1", want: false},
		{addr: "203.0.113.1", want: false},
		{addr: "198.18.0.1", want: false},
		{addr: "224.0.0.1", want: false},
		{addr: "240.0.0.1", want: false},
		{addr: "255.255.255.255", want: false},
		{addr: "::", want: false},
		{addr: "::1", want: false},
		{addr: "fe80::1", want: false},
		{addr: "fd00::1", want: false},
		{addr: "fc00::1", want: false},
		{addr: "ff02::1", want: false},
		{addr: "2001:db8::1", want: false},
		{addr: "2002::1", want: false},
		{addr: "::ffff:10.0.0.1", want: false},
		{addr: "64:ff9b::7f00:1", want: false},
	}

	for _, tt := range tests {
		t.Run(tt.addr, func(t *testing.T) {
			addr := netip.MustParseAddr(tt.addr)
			if got := IsPublicAddress(addr); got != tt.want {
				t.Errorf("IsPublicAddress(%s) = %v, want %v", tt.addr, got, tt.want)
			}
		})
	}
}
