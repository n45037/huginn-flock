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

package protocol

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestSnapshotMatchesVersion keeps the compiled constants honest about the
// vendored protocol snapshot.
func TestSnapshotMatchesVersion(t *testing.T) {
	root := filepath.Join("..", "..", "spec")

	versionBytes, err := os.ReadFile(filepath.Join(root, "SPEC_VERSION"))
	if err != nil {
		t.Fatalf("read SPEC_VERSION: %v", err)
	}
	if got := strings.TrimSpace(string(versionBytes)); got != SpecVersion {
		t.Errorf("SPEC_VERSION = %q, want %q", got, SpecVersion)
	}

	sourceBytes, err := os.ReadFile(filepath.Join(root, "SPEC_SOURCE"))
	if err != nil {
		t.Fatalf("read SPEC_SOURCE: %v", err)
	}
	fields := make(map[string]string)
	for _, line := range strings.Split(strings.TrimSpace(string(sourceBytes)), "\n") {
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			t.Fatalf("malformed SPEC_SOURCE line %q", line)
		}
		fields[key] = value
	}
	if fields["spec_version"] != SpecVersion {
		t.Errorf("SPEC_SOURCE spec_version = %q, want %q", fields["spec_version"], SpecVersion)
	}
	if fields["source_repository"] != "huginn-protocol" {
		t.Errorf("SPEC_SOURCE source_repository = %q", fields["source_repository"])
	}

	manifest, err := os.ReadFile(filepath.Join(root, "manifest.json"))
	if err != nil {
		t.Fatalf("read manifest.json: %v", err)
	}
	sum := sha256.Sum256(manifest)
	if got := hex.EncodeToString(sum[:]); got != fields["manifest_sha256"] {
		t.Errorf("manifest sha256 = %q, want %q", got, fields["manifest_sha256"])
	}
}
