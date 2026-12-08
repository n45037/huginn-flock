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

package store

import (
	"bytes"
	"context"
	"crypto/sha256"
	"testing"
	"time"
)

func tokenHash(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

func TestSyncAdminTokens(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Millisecond)

	full := AdminTokenSpec{
		ID:           "adt_01ARZ3NDEKTSV4RRFFQ69G5FAV",
		Hash:         tokenHash("first-operator-token-0123456789"),
		Label:        "primary",
		Capabilities: []string{CapabilityAdmin},
	}
	readOnly := AdminTokenSpec{
		ID:           "adt_01ARZ3NDEKTSV4RRFFQ69G5FAW",
		Hash:         tokenHash("second-operator-token-0123456789"),
		Label:        "dashboards",
		Capabilities: []string{CapabilityReadOnly},
	}

	if err := store.SyncAdminTokens(ctx, []AdminTokenSpec{full, readOnly}, now); err != nil {
		t.Fatalf("SyncAdminTokens: %v", err)
	}
	tokens, err := store.ListActiveAdminTokens(ctx)
	if err != nil {
		t.Fatalf("ListActiveAdminTokens: %v", err)
	}
	if len(tokens) != 2 {
		t.Fatalf("active tokens = %d, want 2", len(tokens))
	}
	if tokens[0].ID != full.ID || tokens[0].Label != "primary" {
		t.Errorf("first token = %+v", tokens[0])
	}
	if !bytes.Equal(tokens[0].Hash, full.Hash) {
		t.Error("stored hash differs from configured hash")
	}
	if tokens[1].ID != readOnly.ID {
		t.Errorf("second token id = %q, want %q", tokens[1].ID, readOnly.ID)
	}

	// Re-syncing the same digest keeps the original ID even when the caller
	// generates a fresh ULID.
	resynced := full
	resynced.ID = "adt_01ARZ3NDEKTSV4RRFFQ69G5FAX"
	resynced.Label = "rotated-label"
	if err := store.SyncAdminTokens(ctx, []AdminTokenSpec{resynced}, now.Add(time.Minute)); err != nil {
		t.Fatalf("SyncAdminTokens resync: %v", err)
	}
	tokens, err = store.ListActiveAdminTokens(ctx)
	if err != nil {
		t.Fatalf("ListActiveAdminTokens resync: %v", err)
	}
	if len(tokens) != 1 {
		t.Fatalf("active tokens after revoke = %d, want 1", len(tokens))
	}
	if tokens[0].ID != full.ID {
		t.Errorf("token id changed on resync: %q", tokens[0].ID)
	}
	if tokens[0].Label != "rotated-label" {
		t.Errorf("label = %q, want rotated-label", tokens[0].Label)
	}

	// Re-adding a removed token reactivates the existing row.
	if err := store.SyncAdminTokens(ctx, []AdminTokenSpec{full, readOnly}, now.Add(2*time.Minute)); err != nil {
		t.Fatalf("SyncAdminTokens re-add: %v", err)
	}
	tokens, err = store.ListActiveAdminTokens(ctx)
	if err != nil {
		t.Fatalf("ListActiveAdminTokens re-add: %v", err)
	}
	if len(tokens) != 2 {
		t.Fatalf("active tokens after re-add = %d, want 2", len(tokens))
	}
	found := false
	for _, token := range tokens {
		if token.ID == readOnly.ID {
			found = true
		}
	}
	if !found {
		t.Error("re-added token did not reactivate")
	}
}

func TestSyncAdminTokensEmptyRevokesAll(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Millisecond)

	spec := AdminTokenSpec{
		ID:           "adt_01ARZ3NDEKTSV4RRFFQ69G5FAV",
		Hash:         tokenHash("operator-token-0123456789abcdef"),
		Label:        "primary",
		Capabilities: []string{CapabilityAdmin},
	}
	if err := store.SyncAdminTokens(ctx, []AdminTokenSpec{spec}, now); err != nil {
		t.Fatalf("SyncAdminTokens: %v", err)
	}
	if err := store.SyncAdminTokens(ctx, nil, now.Add(time.Minute)); err != nil {
		t.Fatalf("SyncAdminTokens empty: %v", err)
	}
	tokens, err := store.ListActiveAdminTokens(ctx)
	if err != nil {
		t.Fatalf("ListActiveAdminTokens: %v", err)
	}
	if len(tokens) != 0 {
		t.Fatalf("active tokens = %d, want 0", len(tokens))
	}
}

func TestSyncAdminTokensRejectsBadHash(t *testing.T) {
	store := newTestStore(t)
	err := store.SyncAdminTokens(context.Background(), []AdminTokenSpec{{
		ID:   "adt_01ARZ3NDEKTSV4RRFFQ69G5FAV",
		Hash: []byte("short"),
	}}, time.Now())
	if err == nil {
		t.Fatal("expected error for a non-SHA-256 hash")
	}
}
