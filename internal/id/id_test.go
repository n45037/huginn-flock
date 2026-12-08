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

package id

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestValid(t *testing.T) {
	tests := []struct {
		name  string
		value string
		want  bool
	}{
		{name: "fixture", value: "01ARZ3NDEKTSV4RRFFQ69G5FAV", want: true},
		{name: "zero", value: "00000000000000000000000000", want: true},
		{name: "maximum", value: "7ZZZZZZZZZZZZZZZZZZZZZZZZZ", want: true},
		{name: "overflow", value: "8ZZZZZZZZZZZZZZZZZZZZZZZZZ", want: false},
		{name: "short", value: "01ARZ3NDEKTSV4RRFFQ69G5FA", want: false},
		{name: "long", value: "01ARZ3NDEKTSV4RRFFQ69G5FAVV", want: false},
		{name: "lowercase", value: "01arz3ndektsv4rrffq69g5fav", want: false},
		{name: "invalid letter I", value: "01ARZ3NDEKTSV4RRFFQ69G5FAI", want: false},
		{name: "invalid letter U", value: "01ARZ3NDEKTSV4RRFFQ69G5FAU", want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Valid(tt.value); got != tt.want {
				t.Errorf("Valid(%q) = %v, want %v", tt.value, got, tt.want)
			}
		})
	}
}

func TestHasPrefix(t *testing.T) {
	const fixture = "nst_01ARZ3NDEKTSV4RRFFQ69G5FAV"
	if !HasPrefix("nst", fixture) {
		t.Error("HasPrefix rejected a valid nest ID")
	}
	if HasPrefix("rpt", fixture) {
		t.Error("HasPrefix accepted the wrong prefix")
	}
	if HasPrefix("nst", "nst_not-a-ulid") {
		t.Error("HasPrefix accepted an invalid ULID")
	}
}

func TestNewWith(t *testing.T) {
	zero := bytes.NewReader(make([]byte, 16))
	got, err := NewWith("chl", time.UnixMilli(1), zero)
	if err != nil {
		t.Fatalf("NewWith: %v", err)
	}
	want := "chl_0000000001" + strings.Repeat("0", 16)
	if got != want {
		t.Errorf("NewWith = %q, want %q", got, want)
	}
	if !HasPrefix("chl", got) {
		t.Errorf("NewWith produced invalid ID %q", got)
	}
}

func TestNewWithRejectsBadPrefix(t *testing.T) {
	for _, prefix := range []string{"", "CHL", "c-hl", "toolongprefix1"} {
		if _, err := NewWith(prefix, time.Now(), bytes.NewReader(make([]byte, 16))); err == nil {
			t.Errorf("NewWith(%q) accepted an invalid prefix", prefix)
		}
	}
}

func TestNewWithReaderFailure(t *testing.T) {
	if _, err := NewWith("chl", time.Now(), failingReader{}); err == nil {
		t.Fatal("NewWith accepted a failing random source")
	}
}

func TestNewIsUnique(t *testing.T) {
	seen := make(map[string]struct{}, 100)
	for i := 0; i < 100; i++ {
		value, err := New("rpt")
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		if !HasPrefix("rpt", value) {
			t.Fatalf("New produced %q", value)
		}
		if _, ok := seen[value]; ok {
			t.Fatalf("duplicate ID %q", value)
		}
		seen[value] = struct{}{}
	}
}

type failingReader struct{}

func (failingReader) Read([]byte) (int, error) {
	return 0, errors.New("no randomness")
}
