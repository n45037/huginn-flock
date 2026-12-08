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

// Package id creates and validates the ULID identifiers used by flock-owned
// records. Entity IDs carry a type prefix, such as chl_ or rpt_.
package id

import (
	"crypto/rand"
	"errors"
	"io"
	"strings"
	"time"
)

const alphabet = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

// New returns prefix_ followed by a fresh 26-character ULID.
func New(prefix string) (string, error) {
	return NewWith(prefix, time.Now(), rand.Reader)
}

// NewWith is New with injectable time and randomness for tests.
func NewWith(prefix string, now time.Time, random io.Reader) (string, error) {
	if !validPrefix(prefix) {
		return "", errors.New("id prefix must be lowercase letters or digits")
	}
	var entropy [10]byte
	if _, err := io.ReadFull(random, entropy[:]); err != nil {
		return "", err
	}

	millis := uint64(now.UnixMilli())
	var out [26]byte
	for i := 0; i < 10; i++ {
		shift := uint(45 - 5*i)
		out[i] = alphabet[(millis>>shift)&31]
	}
	for i := 0; i < 16; i++ {
		start := 79 - 5*i
		var value byte
		for j := 0; j < 5; j++ {
			value = value<<1 | bitAt(entropy[:], start-j)
		}
		out[10+i] = alphabet[value]
	}
	return prefix + "_" + string(out[:]), nil
}

// Valid reports whether value is a canonical 26-character ULID.
func Valid(value string) bool {
	if len(value) != 26 || value != strings.ToUpper(value) {
		return false
	}
	// The first character carries the two leading padding bits; values above 7
	// would overflow 128 bits.
	if value[0] < '0' || value[0] > '7' {
		return false
	}
	for i := 0; i < len(value); i++ {
		if strings.IndexByte(alphabet, value[i]) < 0 {
			return false
		}
	}
	return true
}

func bitAt(data []byte, position int) byte {
	index := len(data) - 1 - position/8
	return (data[index] >> (position % 8)) & 1
}

// HasPrefix reports whether value is prefix_ followed by a valid ULID.
func HasPrefix(prefix, value string) bool {
	rest, ok := strings.CutPrefix(value, prefix+"_")
	return ok && Valid(rest)
}

func validPrefix(prefix string) bool {
	if prefix == "" || len(prefix) > 12 {
		return false
	}
	for i := 0; i < len(prefix); i++ {
		c := prefix[i]
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') {
			continue
		}
		return false
	}
	return true
}
