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
	"strings"
	"testing"
	"time"
)

func setNestHealthState(t *testing.T, store *Store, nestID, status string, nextCheckAt time.Time) {
	t.Helper()
	if _, err := store.pool.Exec(context.Background(), `
		UPDATE nests SET status = $2, next_check_at = $3 WHERE nest_id = $1
	`, nestID, status, nextCheckAt); err != nil {
		t.Fatalf("set health state: %v", err)
	}
}

func TestClaimDueNests(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Millisecond)

	due := testNest(now)
	if err := store.CreateNest(ctx, due); err != nil {
		t.Fatalf("CreateNest due: %v", err)
	}
	setNestHealthState(t, store, due.NestID, StatusListed, now)
	future := testNest(now)
	future.NestID = "nst_01ARZ3NDEKTSV4RRFFQ69G5FAW"
	future.URL = "https://future.example.test"
	if err := store.CreateNest(ctx, future); err != nil {
		t.Fatalf("CreateNest future: %v", err)
	}
	setNestHealthState(t, store, future.NestID, StatusListed, now.Add(time.Hour))

	delisted := testNest(now)
	delisted.NestID = "nst_01ARZ3NDEKTSV4RRFFQ69G5FAX"
	delisted.URL = "https://delisted.example.test"
	if err := store.CreateNest(ctx, delisted); err != nil {
		t.Fatalf("CreateNest delisted: %v", err)
	}
	setNestHealthState(t, store, delisted.NestID, StatusDelisted, now)

	lease := 30 * time.Second
	claimed, err := store.ClaimDueNests(ctx, now, 10, lease)
	if err != nil {
		t.Fatalf("ClaimDueNests: %v", err)
	}
	if len(claimed) != 1 || claimed[0].NestID != due.NestID {
		t.Fatalf("claimed = %+v, want only %s", claimed, due.NestID)
	}
	if claimed[0].URL != due.URL || claimed[0].PublicKey != due.PublicKey {
		t.Errorf("claimed identity = %+v", claimed[0])
	}

	got, err := store.GetNest(ctx, due.NestID)
	if err != nil {
		t.Fatalf("GetNest: %v", err)
	}
	if !got.NextCheckAt.Equal(now.Add(lease)) {
		t.Errorf("next_check_at = %v, want %v", got.NextCheckAt, now.Add(lease))
	}

	// The lease hides the record from a second claimer.
	claimed, err = store.ClaimDueNests(ctx, now.Add(lease-time.Second), 10, lease)
	if err != nil {
		t.Fatalf("second ClaimDueNests: %v", err)
	}
	if len(claimed) != 0 {
		t.Fatalf("second claim = %+v, want none", claimed)
	}

	// Once the lease expires the record is due again.
	claimed, err = store.ClaimDueNests(ctx, now.Add(lease), 10, lease)
	if err != nil {
		t.Fatalf("claim after lease: %v", err)
	}
	if len(claimed) != 1 || claimed[0].NestID != due.NestID {
		t.Fatalf("claim after lease = %+v", claimed)
	}
}

func TestClaimDueNestsLimit(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Millisecond)

	for i := 0; i < 3; i++ {
		nest := testNest(now)
		nest.NestID = []string{
			"nst_01ARZ3NDEKTSV4RRFFQ69G5FAV",
			"nst_01ARZ3NDEKTSV4RRFFQ69G5FAW",
			"nst_01ARZ3NDEKTSV4RRFFQ69G5FAX",
		}[i]
		nest.URL = []string{
			"https://one.example.test",
			"https://two.example.test",
			"https://three.example.test",
		}[i]
		if err := store.CreateNest(ctx, nest); err != nil {
			t.Fatalf("CreateNest %d: %v", i, err)
		}
		setNestHealthState(t, store, nest.NestID, StatusListed, now)
	}

	claimed, err := store.ClaimDueNests(ctx, now, 2, time.Minute)
	if err != nil {
		t.Fatalf("ClaimDueNests: %v", err)
	}
	if len(claimed) != 2 {
		t.Fatalf("claimed %d nests, want 2", len(claimed))
	}

	claimed, err = store.ClaimDueNests(ctx, now, 0, time.Minute)
	if err != nil {
		t.Fatalf("ClaimDueNests zero: %v", err)
	}
	if len(claimed) != 0 {
		t.Fatalf("zero limit claimed %+v", claimed)
	}
	if _, err := store.ClaimDueNests(ctx, now, 1, 0); err == nil {
		t.Fatal("ClaimDueNests with zero lease succeeded")
	}
}

func TestHealthThresholdAndRecovery(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Millisecond)
	nest := testNest(now)
	if err := store.CreateNest(ctx, nest); err != nil {
		t.Fatalf("CreateNest: %v", err)
	}

	for i := 1; i <= 2; i++ {
		result, err := store.RecordHealthFailure(ctx, nest.NestID, now.Add(time.Duration(i)*time.Minute), 3, "connection refused", now.Add(time.Duration(i+1)*time.Minute))
		if err != nil {
			t.Fatalf("RecordHealthFailure %d: %v", i, err)
		}
		if result.Status != StatusListed || result.ConsecutiveFailures != i {
			t.Errorf("failure %d result = %+v", i, result)
		}
	}

	result, err := store.RecordHealthFailure(ctx, nest.NestID, now.Add(3*time.Minute), 3, "connection refused", now.Add(10*time.Minute))
	if err != nil {
		t.Fatalf("RecordHealthFailure threshold: %v", err)
	}
	if result.Status != StatusUnreachable || result.ConsecutiveFailures != 3 {
		t.Fatalf("threshold result = %+v, want unreachable/3", result)
	}

	got, err := store.GetNest(ctx, nest.NestID)
	if err != nil {
		t.Fatalf("GetNest: %v", err)
	}
	if got.Status != StatusUnreachable {
		t.Errorf("status = %q", got.Status)
	}
	if got.LastError == nil || *got.LastError != "connection refused" {
		t.Errorf("last_error = %v", got.LastError)
	}
	if !got.VerifiedAt.Equal(now) || !got.LastSeenAt.Equal(now) {
		t.Errorf("failed checks changed observation times: verified=%v last_seen=%v", got.VerifiedAt, got.LastSeenAt)
	}

	recoveredAt := now.Add(time.Hour)
	nextCheck := recoveredAt.Add(5 * time.Minute)
	status, err := store.RecordHealthSuccess(ctx, nest.NestID, recoveredAt, nextCheck)
	if err != nil {
		t.Fatalf("RecordHealthSuccess: %v", err)
	}
	if status != StatusListed {
		t.Fatalf("success status = %q", status)
	}

	got, err = store.GetNest(ctx, nest.NestID)
	if err != nil {
		t.Fatalf("GetNest recovered: %v", err)
	}
	if got.Status != StatusListed || got.ConsecutiveFailures != 0 || got.LastError != nil {
		t.Errorf("recovered state = %+v", got)
	}
	if !got.VerifiedAt.Equal(recoveredAt) || !got.LastSeenAt.Equal(recoveredAt) {
		t.Errorf("recovered timestamps = %v %v", got.VerifiedAt, got.LastSeenAt)
	}
	if !got.NextCheckAt.Equal(nextCheck) {
		t.Errorf("next_check_at = %v, want %v", got.NextCheckAt, nextCheck)
	}

	// Unknown records are reported, not silently ignored.
	if _, err := store.RecordHealthFailure(ctx, "nst_01ARZ3NDEKTSV4RRFFQ69G5FAZ", now, 3, "x", now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("failure unknown = %v, want ErrNotFound", err)
	}
	if _, err := store.RecordHealthSuccess(ctx, "nst_01ARZ3NDEKTSV4RRFFQ69G5FAZ", now, now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("success unknown = %v, want ErrNotFound", err)
	}
}

func TestHealthErrorBounded(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Millisecond)
	nest := testNest(now)
	if err := store.CreateNest(ctx, nest); err != nil {
		t.Fatalf("CreateNest: %v", err)
	}

	if _, err := store.RecordHealthFailure(ctx, nest.NestID, now, 3, strings.Repeat("x", MaxLastErrorLength+100), now.Add(time.Minute)); err != nil {
		t.Fatalf("RecordHealthFailure: %v", err)
	}
	got, err := store.GetNest(ctx, nest.NestID)
	if err != nil {
		t.Fatalf("GetNest: %v", err)
	}
	if got.LastError == nil || len(*got.LastError) != MaxLastErrorLength {
		t.Errorf("last_error length = %d, want %d", len(*got.LastError), MaxLastErrorLength)
	}
}

func TestHealthNeverChangesDelisted(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Millisecond)
	nest := testNest(now)
	if err := store.CreateNest(ctx, nest); err != nil {
		t.Fatalf("CreateNest: %v", err)
	}
	setNestHealthState(t, store, nest.NestID, StatusListed, now)

	// Claim a record, then delist it while the check is in flight.
	claimed, err := store.ClaimDueNests(ctx, now, 1, time.Minute)
	if err != nil || len(claimed) != 1 {
		t.Fatalf("ClaimDueNests = %+v, %v", claimed, err)
	}
	setNestHealthState(t, store, nest.NestID, StatusDelisted, now)

	if _, err := store.RecordHealthFailure(ctx, nest.NestID, now.Add(time.Second), 1, "offline", now.Add(time.Minute)); err != nil {
		t.Fatalf("RecordHealthFailure: %v", err)
	}
	got, err := store.GetNest(ctx, nest.NestID)
	if err != nil {
		t.Fatalf("GetNest: %v", err)
	}
	if got.Status != StatusDelisted {
		t.Fatalf("failure changed delisted status to %q", got.Status)
	}

	if _, err := store.RecordHealthSuccess(ctx, nest.NestID, now.Add(2*time.Second), now.Add(5*time.Minute)); err != nil {
		t.Fatalf("RecordHealthSuccess: %v", err)
	}
	got, err = store.GetNest(ctx, nest.NestID)
	if err != nil {
		t.Fatalf("GetNest after success: %v", err)
	}
	if got.Status != StatusDelisted {
		t.Fatalf("success changed delisted status to %q", got.Status)
	}

	claimed, err = store.ClaimDueNests(ctx, now.Add(time.Hour), 10, time.Minute)
	if err != nil {
		t.Fatalf("ClaimDueNests delisted: %v", err)
	}
	if len(claimed) != 0 {
		t.Fatalf("claimed delisted records: %+v", claimed)
	}
}

func TestTriggerNestCheck(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Millisecond)
	nest := testNest(now)
	if err := store.CreateNest(ctx, nest); err != nil {
		t.Fatalf("CreateNest: %v", err)
	}
	setNestHealthState(t, store, nest.NestID, StatusListed, now.Add(time.Hour))

	if err := store.TriggerNestCheck(ctx, nest.NestID, now); err != nil {
		t.Fatalf("TriggerNestCheck: %v", err)
	}
	got, err := store.GetNest(ctx, nest.NestID)
	if err != nil {
		t.Fatalf("GetNest: %v", err)
	}
	if !got.NextCheckAt.Equal(now) {
		t.Errorf("next_check_at = %v, want %v", got.NextCheckAt, now)
	}

	setNestHealthState(t, store, nest.NestID, StatusDelisted, now.Add(time.Hour))
	if err := store.TriggerNestCheck(ctx, nest.NestID, now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("TriggerNestCheck delisted = %v, want ErrNotFound", err)
	}
	if err := store.TriggerNestCheck(ctx, "nst_01ARZ3NDEKTSV4RRFFQ69G5FAZ", now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("TriggerNestCheck unknown = %v, want ErrNotFound", err)
	}
}
