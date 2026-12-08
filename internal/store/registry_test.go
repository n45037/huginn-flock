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
	"context"
	"errors"
	"reflect"
	"testing"
	"time"
)

func testNest(now time.Time) *Nest {
	description := "A test-only nest."
	iconURL := "https://nest.example.test/icon.png"
	return &Nest{
		NestID:          "nst_01ARZ3NDEKTSV4RRFFQ69G5FAV",
		URL:             "https://nest.example.test",
		Name:            "Example Nest",
		Description:     &description,
		IconURL:         &iconURL,
		SpecVersion:     "1.0.0-rc.1",
		PublicKey:       "11qYAYKxCrfVS_7TyWQHOg7hcvPapiMlrwIaaPcHURo",
		APIVersions:     []string{"v1"},
		APIBaseURL:      "https://nest.example.test/api/v1",
		GatewayVersions: []string{"1"},
		GatewayURL:      "wss://nest.example.test/gateway/v1",
		Features:        map[string]bool{"media": true, "flock_registration": true},
		Limits:          &Limits{MessageLength: 4000, AttachmentMB: 25},
		Software:        &Software{Name: "huginn-nest", Version: "0.1.0"},
		Tags:            []string{"gaming", "community"},
		Status:          StatusListed,
		VerifiedAt:      now,
		LastSeenAt:      now,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
}

func newTestStore(t *testing.T) *Store {
	t.Helper()
	pool := newTestPool(t)
	migrateTestDatabase(t, pool)
	return New(pool)
}

func TestNestCreateAndGet(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Millisecond)
	nest := testNest(now)

	if err := store.CreateNest(ctx, nest); err != nil {
		t.Fatalf("CreateNest: %v", err)
	}

	got, err := store.GetNest(ctx, nest.NestID)
	if err != nil {
		t.Fatalf("GetNest: %v", err)
	}

	if got.NestID != nest.NestID || got.URL != nest.URL || got.Name != nest.Name {
		t.Errorf("nest identity = %+v", got)
	}
	if got.Description == nil || *got.Description != *nest.Description {
		t.Errorf("description = %v", got.Description)
	}
	if got.IconURL == nil || *got.IconURL != *nest.IconURL {
		t.Errorf("icon = %v", got.IconURL)
	}
	if !reflect.DeepEqual(got.APIVersions, nest.APIVersions) {
		t.Errorf("api versions = %v", got.APIVersions)
	}
	if !reflect.DeepEqual(got.Features, nest.Features) {
		t.Errorf("features = %v", got.Features)
	}
	if got.Limits == nil || *got.Limits != *nest.Limits {
		t.Errorf("limits = %v", got.Limits)
	}
	if got.Software == nil || *got.Software != *nest.Software {
		t.Errorf("software = %v", got.Software)
	}
	if !reflect.DeepEqual(got.Tags, []string{"community", "gaming"}) {
		t.Errorf("tags = %v", got.Tags)
	}
	if got.Status != StatusListed {
		t.Errorf("status = %q", got.Status)
	}
	if !got.VerifiedAt.Equal(now) || !got.LastSeenAt.Equal(now) || !got.CreatedAt.Equal(now) || !got.UpdatedAt.Equal(now) {
		t.Errorf("timestamps = %v %v %v %v", got.VerifiedAt, got.LastSeenAt, got.CreatedAt, got.UpdatedAt)
	}
}

func TestNestCreateConflicts(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Millisecond)
	first := testNest(now)
	if err := store.CreateNest(ctx, first); err != nil {
		t.Fatalf("CreateNest: %v", err)
	}

	duplicateID := testNest(now)
	duplicateID.URL = "https://other.example.test"
	if err := store.CreateNest(ctx, duplicateID); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate nest ID error = %v, want ErrConflict", err)
	}

	duplicateURL := testNest(now)
	duplicateURL.NestID = "nst_01ARZ3NDEKTSV4RRFFQ69G5FAW"
	if err := store.CreateNest(ctx, duplicateURL); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate URL error = %v, want ErrConflict", err)
	}
}

func TestNestDeleteAndURLReuse(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Millisecond)

	first := testNest(now)
	if err := store.CreateNest(ctx, first); err != nil {
		t.Fatalf("CreateNest: %v", err)
	}
	if err := store.DeleteNest(ctx, first.NestID); err != nil {
		t.Fatalf("DeleteNest: %v", err)
	}
	if _, err := store.GetNest(ctx, first.NestID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetNest after delete = %v, want ErrNotFound", err)
	}
	if err := store.DeleteNest(ctx, first.NestID); err != nil {
		t.Fatalf("second DeleteNest: %v", err)
	}

	// A deleted record may be registered again with the same nest ID or URL.
	again := testNest(now.Add(time.Minute))
	if err := store.CreateNest(ctx, again); err != nil {
		t.Fatalf("re-register: %v", err)
	}
	if err := store.DeleteNest(ctx, again.NestID); err != nil {
		t.Fatalf("delete re-registered: %v", err)
	}

	reusedURL := testNest(now.Add(2 * time.Minute))
	reusedURL.NestID = "nst_01ARZ3NDEKTSV4RRFFQ69G5FAW"
	if err := store.CreateNest(ctx, reusedURL); err != nil {
		t.Fatalf("reuse deleted URL: %v", err)
	}
}

func TestDelistedRecordRules(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Millisecond)
	nest := testNest(now)
	if err := store.CreateNest(ctx, nest); err != nil {
		t.Fatalf("CreateNest: %v", err)
	}
	if _, err := store.pool.Exec(ctx, `UPDATE nests SET status = 'delisted' WHERE nest_id = $1`, nest.NestID); err != nil {
		t.Fatalf("delist: %v", err)
	}

	updated := testNest(now.Add(time.Minute))
	if err := store.UpdateNest(ctx, updated); !errors.Is(err, ErrNotFound) {
		t.Fatalf("UpdateNest delisted = %v, want ErrNotFound", err)
	}
	if err := store.DeleteNest(ctx, nest.NestID); !errors.Is(err, ErrConflict) {
		t.Fatalf("DeleteNest delisted = %v, want ErrConflict", err)
	}

	// A delisted URL no longer blocks a new registration.
	replacement := testNest(now.Add(2 * time.Minute))
	replacement.NestID = "nst_01ARZ3NDEKTSV4RRFFQ69G5FAW"
	if err := store.CreateNest(ctx, replacement); err != nil {
		t.Fatalf("register delisted URL: %v", err)
	}
}

func TestNestUpdate(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Millisecond)
	nest := testNest(now)
	if err := store.CreateNest(ctx, nest); err != nil {
		t.Fatalf("CreateNest: %v", err)
	}

	later := now.Add(10 * time.Minute)
	updated := testNest(later)
	updated.URL = "https://nest.example.test/community"
	updated.Name = "Updated Nest"
	updated.Tags = []string{"updated"}
	updated.Features = map[string]bool{"media": false, "flock_registration": true}
	updated.Limits = nil
	updated.Software = nil

	if err := store.UpdateNest(ctx, updated); err != nil {
		t.Fatalf("UpdateNest: %v", err)
	}
	got, err := store.GetNest(ctx, nest.NestID)
	if err != nil {
		t.Fatalf("GetNest: %v", err)
	}
	if got.URL != updated.URL || got.Name != updated.Name {
		t.Errorf("updated identity = %+v", got)
	}
	if !reflect.DeepEqual(got.Tags, []string{"updated"}) {
		t.Errorf("tags = %v", got.Tags)
	}
	if got.Limits != nil {
		t.Errorf("limits = %v, want nil", got.Limits)
	}
	if got.Software != nil {
		t.Errorf("software = %v, want nil", got.Software)
	}
	if !got.UpdatedAt.Equal(later) {
		t.Errorf("updated_at = %v, want %v", got.UpdatedAt, later)
	}

	unknown := testNest(later)
	unknown.NestID = "nst_01ARZ3NDEKTSV4RRFFQ69G5FAW"
	if err := store.UpdateNest(ctx, unknown); !errors.Is(err, ErrNotFound) {
		t.Fatalf("UpdateNest unknown = %v, want ErrNotFound", err)
	}
}

func TestChallenges(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Millisecond)
	hash := []byte{1, 2, 3, 4}

	if err := store.CreateChallenge(ctx, "chl_01ARZ3NDEKTSV4RRFFQ69G5FAV", "nst_01ARZ3NDEKTSV4RRFFQ69G5FAV", ActionRegister, "https://nest.example.test", hash, now.Add(5*time.Minute)); err != nil {
		t.Fatalf("CreateChallenge: %v", err)
	}
	if err := store.CreateChallenge(ctx, "chl_01ARZ3NDEKTSV4RRFFQ69G5FAW", "nst_01ARZ3NDEKTSV4RRFFQ69G5FAV", ActionRegister, "https://nest.example.test", hash, now.Add(5*time.Minute)); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate hash = %v, want ErrConflict", err)
	}

	challenge, err := store.LookupChallenge(ctx, hash)
	if err != nil {
		t.Fatalf("LookupChallenge: %v", err)
	}
	if challenge.Action != ActionRegister || challenge.NestID != "nst_01ARZ3NDEKTSV4RRFFQ69G5FAV" {
		t.Errorf("challenge = %+v", challenge)
	}
	if challenge.UsedAt != nil {
		t.Errorf("used_at = %v, want nil", challenge.UsedAt)
	}

	count, err := store.CountActiveChallenges(ctx, challenge.NestID, now)
	if err != nil {
		t.Fatalf("CountActiveChallenges: %v", err)
	}
	if count != 1 {
		t.Errorf("active count = %d, want 1", count)
	}

	consumed, err := store.ConsumeChallenge(ctx, challenge.ID, now)
	if err != nil || !consumed {
		t.Fatalf("ConsumeChallenge = %v, %v", consumed, err)
	}
	consumed, err = store.ConsumeChallenge(ctx, challenge.ID, now)
	if err != nil || consumed {
		t.Fatalf("second ConsumeChallenge = %v, %v", consumed, err)
	}
	challenge, err = store.LookupChallenge(ctx, hash)
	if err != nil {
		t.Fatalf("LookupChallenge after consume: %v", err)
	}
	if challenge.UsedAt == nil {
		t.Error("used_at is nil after consume")
	}

	count, err = store.CountActiveChallenges(ctx, challenge.NestID, now)
	if err != nil {
		t.Fatalf("CountActiveChallenges: %v", err)
	}
	if count != 0 {
		t.Errorf("active count = %d, want 0", count)
	}

	expiredHash := []byte{9, 9, 9}
	if err := store.CreateChallenge(ctx, "chl_01ARZ3NDEKTSV4RRFFQ69G5FAX", challenge.NestID, ActionUpdate, "https://nest.example.test", expiredHash, now.Add(-time.Minute)); err != nil {
		t.Fatalf("CreateChallenge expired: %v", err)
	}
	expired, err := store.LookupChallenge(ctx, expiredHash)
	if err != nil {
		t.Fatalf("LookupChallenge expired: %v", err)
	}
	consumed, err = store.ConsumeChallenge(ctx, expired.ID, now)
	if err != nil || consumed {
		t.Fatalf("consume expired = %v, %v", consumed, err)
	}

	if _, err := store.LookupChallenge(ctx, []byte{7}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown challenge = %v, want ErrNotFound", err)
	}
}
