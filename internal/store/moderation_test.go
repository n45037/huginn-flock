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
	"encoding/json"
	"errors"
	"testing"
	"time"
)

func managedNest(nestID, url, status string, createdAt time.Time) *Nest {
	nest := testNest(createdAt)
	nest.NestID = nestID
	nest.URL = url
	nest.Status = status
	return nest
}

func auditEntry(t *testing.T, id string, now time.Time, action, target string) AdminAudit {
	t.Helper()
	metadata, err := json.Marshal(map[string]any{"action": action})
	if err != nil {
		t.Fatalf("marshal audit metadata: %v", err)
	}
	return AdminAudit{
		ID:        id,
		Actor:     "adt_01ARZ3NDEKTSV4RRFFQ69G5FAV",
		Action:    action,
		Target:    target,
		Metadata:  metadata,
		CreatedAt: now,
	}
}

func TestListAdminNests(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Millisecond)

	nests := []*Nest{
		managedNest("nst_01ARZ3NDEKTSV4RRFFQ69G5FAA", "https://a.example.test", StatusListed, now.Add(-2*time.Minute)),
		managedNest("nst_01ARZ3NDEKTSV4RRFFQ69G5FAB", "https://b.example.test", StatusUnreachable, now.Add(-time.Minute)),
		managedNest("nst_01ARZ3NDEKTSV4RRFFQ69G5FAC", "https://c.example.test", StatusDelisted, now),
	}
	for _, nest := range nests {
		if err := store.CreateNest(ctx, nest); err != nil {
			t.Fatalf("CreateNest %s: %v", nest.NestID, err)
		}
	}

	all, err := store.ListAdminNests(ctx, AdminNestQuery{Limit: 10})
	if err != nil {
		t.Fatalf("ListAdminNests: %v", err)
	}
	if len(all) != 3 {
		t.Fatalf("all nests = %d, want 3", len(all))
	}
	if all[0].NestID != nests[2].NestID || all[1].NestID != nests[1].NestID || all[2].NestID != nests[0].NestID {
		t.Errorf("order = %q, %q, %q", all[0].NestID, all[1].NestID, all[2].NestID)
	}
	if all[0].Status != StatusDelisted {
		t.Errorf("delisted record missing from admin list: %+v", all[0])
	}

	filtered, err := store.ListAdminNests(ctx, AdminNestQuery{Limit: 10, Status: StatusDelisted})
	if err != nil {
		t.Fatalf("ListAdminNests status: %v", err)
	}
	if len(filtered) != 1 || filtered[0].NestID != nests[2].NestID {
		t.Fatalf("status filter = %+v", filtered)
	}

	page, err := store.ListAdminNests(ctx, AdminNestQuery{Limit: 2})
	if err != nil {
		t.Fatalf("ListAdminNests page: %v", err)
	}
	if len(page) != 3 {
		t.Fatalf("page rows = %d, want 3", len(page))
	}
	next, err := store.ListAdminNests(ctx, AdminNestQuery{
		Limit: 10,
		After: &AdminNestKey{CreatedAt: page[1].CreatedAt, NestID: page[1].NestID},
	})
	if err != nil {
		t.Fatalf("ListAdminNests after: %v", err)
	}
	if len(next) != 1 || next[0].NestID != nests[0].NestID {
		t.Errorf("keyset page = %+v", next)
	}
}

func TestModerateNestDelistAndRelist(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Millisecond)
	lastError := "connection refused"

	nest := managedNest("nst_01ARZ3NDEKTSV4RRFFQ69G5FAA", "https://moderate.example.test", StatusListed, now)
	nest.ConsecutiveFailures = 3
	nest.LastError = &lastError
	if err := store.CreateNest(ctx, nest); err != nil {
		t.Fatalf("CreateNest: %v", err)
	}

	delistAudit := auditEntry(t, "aud_01ARZ3NDEKTSV4RRFFQ69G5FAV", now.Add(time.Minute), "nest.delist", nest.NestID)
	delisted, err := store.ModerateNest(ctx, NestModeration{
		NestID: nest.NestID,
		Listed: false,
		Now:    now.Add(time.Minute),
		Audit:  delistAudit,
	})
	if err != nil {
		t.Fatalf("ModerateNest delist: %v", err)
	}
	if delisted.Status != StatusDelisted {
		t.Errorf("status = %q, want delisted", delisted.Status)
	}
	if _, err := store.GetPublicNest(ctx, nest.NestID); !errors.Is(err, ErrNotFound) {
		t.Errorf("public lookup error = %v, want ErrNotFound", err)
	}

	// Delisting again is idempotent and records another audit entry.
	if _, err := store.ModerateNest(ctx, NestModeration{
		NestID: nest.NestID,
		Listed: false,
		Now:    now.Add(2 * time.Minute),
		Audit:  auditEntry(t, "aud_01ARZ3NDEKTSV4RRFFQ69G5FAW", now.Add(2*time.Minute), "nest.delist", nest.NestID),
	}); err != nil {
		t.Fatalf("ModerateNest second delist: %v", err)
	}

	relistAudit := auditEntry(t, "aud_01ARZ3NDEKTSV4RRFFQ69G5FAX", now.Add(3*time.Minute), "nest.relist", nest.NestID)
	relisted, err := store.ModerateNest(ctx, NestModeration{
		NestID: nest.NestID,
		Listed: true,
		Now:    now.Add(3 * time.Minute),
		Audit:  relistAudit,
	})
	if err != nil {
		t.Fatalf("ModerateNest relist: %v", err)
	}
	if relisted.Status != StatusListed {
		t.Errorf("status = %q, want listed", relisted.Status)
	}
	if relisted.ConsecutiveFailures != 0 {
		t.Errorf("consecutive failures = %d, want 0", relisted.ConsecutiveFailures)
	}
	if relisted.LastError != nil {
		t.Errorf("last error = %v, want nil", relisted.LastError)
	}
	if !relisted.NextCheckAt.Equal(now.Add(3 * time.Minute)) {
		t.Errorf("next check = %s, want the relist time", relisted.NextCheckAt)
	}
	if _, err := store.GetPublicNest(ctx, nest.NestID); err != nil {
		t.Errorf("relisted record is not public: %v", err)
	}

	var auditCount int
	if err := store.Pool().QueryRow(ctx, `
		SELECT count(*) FROM admin_audit WHERE target = $1 AND actor = $2
	`, nest.NestID, relistAudit.Actor).Scan(&auditCount); err != nil {
		t.Fatalf("count audit: %v", err)
	}
	if auditCount != 3 {
		t.Errorf("audit rows = %d, want 3", auditCount)
	}
}

func TestModerateNestRelistURLConflict(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Millisecond)

	hidden := managedNest("nst_01ARZ3NDEKTSV4RRFFQ69G5FAA", "https://shared.example.test", StatusDelisted, now)
	if err := store.CreateNest(ctx, hidden); err != nil {
		t.Fatalf("CreateNest hidden: %v", err)
	}
	active := managedNest("nst_01ARZ3NDEKTSV4RRFFQ69G5FAB", "https://shared.example.test", StatusListed, now.Add(time.Minute))
	if err := store.CreateNest(ctx, active); err != nil {
		t.Fatalf("CreateNest active: %v", err)
	}

	_, err := store.ModerateNest(ctx, NestModeration{
		NestID: hidden.NestID,
		Listed: true,
		Now:    now.Add(2 * time.Minute),
		Audit:  auditEntry(t, "aud_01ARZ3NDEKTSV4RRFFQ69G5FAV", now.Add(2*time.Minute), "nest.relist", hidden.NestID),
	})
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("relist conflict error = %v, want ErrConflict", err)
	}
	record, err := store.GetNest(ctx, hidden.NestID)
	if err != nil {
		t.Fatalf("GetNest: %v", err)
	}
	if record.Status != StatusDelisted {
		t.Errorf("conflicting relist changed status to %q", record.Status)
	}
	var auditCount int
	if err := store.Pool().QueryRow(ctx, `SELECT count(*) FROM admin_audit WHERE target = $1`, hidden.NestID).Scan(&auditCount); err != nil {
		t.Fatalf("count audit: %v", err)
	}
	if auditCount != 0 {
		t.Errorf("audit rows after failed relist = %d, want 0", auditCount)
	}
}

func TestModerateNestNotFound(t *testing.T) {
	store := newTestStore(t)
	now := time.Now().UTC().Truncate(time.Millisecond)
	_, err := store.ModerateNest(context.Background(), NestModeration{
		NestID: "nst_01ARZ3NDEKTSV4RRFFQ69G5FAZ",
		Listed: false,
		Now:    now,
		Audit:  auditEntry(t, "aud_01ARZ3NDEKTSV4RRFFQ69G5FAV", now, "nest.delist", "nst_01ARZ3NDEKTSV4RRFFQ69G5FAZ"),
	})
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("error = %v, want ErrNotFound", err)
	}
}
