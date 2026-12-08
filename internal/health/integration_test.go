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

package health

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/huginn/huginn-flock/internal/store"
	"github.com/huginn/huginn-flock/internal/verify"
	"github.com/huginn/huginn-flock/migrations"
)

// newIntegrationStore creates a disposable schema in TEST_DATABASE_URL and
// applies every migration. It returns both the store and the raw pool so the
// test can force a record due without bypassing store queries.
func newIntegrationStore(t *testing.T) (*store.Store, *pgxpool.Pool) {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	adminPool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(adminPool.Close)
	if err := adminPool.Ping(ctx); err != nil {
		t.Fatalf("ping: %v", err)
	}

	schema := fmt.Sprintf("flock_health_test_%d", time.Now().UnixNano())
	quotedSchema := pgx.Identifier{schema}.Sanitize()
	if _, err := adminPool.Exec(ctx, "CREATE SCHEMA "+quotedSchema); err != nil {
		t.Fatalf("create schema: %v", err)
	}
	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := adminPool.Exec(cleanupCtx, "DROP SCHEMA "+quotedSchema+" CASCADE"); err != nil {
			t.Logf("drop schema: %v", err)
		}
	})

	poolConfig, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatalf("parse config: %v", err)
	}
	// The pg_trgm extension is database-wide and lives in public; disposable
	// test schemas must still be able to resolve its operator classes.
	poolConfig.ConnConfig.RuntimeParams["search_path"] = quotedSchema + ", public"
	pool, err := pgxpool.NewWithConfig(ctx, poolConfig)
	if err != nil {
		t.Fatalf("create pool: %v", err)
	}
	t.Cleanup(pool.Close)

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	if _, err := store.Migrate(ctx, pool, migrations.FS, logger); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return store.New(pool), pool
}

type switchVerifier struct {
	mu  sync.Mutex
	err error
}

func (v *switchVerifier) Verify(_ context.Context, _ string, _ verify.Expectation) (*verify.Document, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.err != nil {
		return nil, v.err
	}
	return &verify.Document{}, nil
}

func (v *switchVerifier) setError(err error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.err = err
}

func integrationNest(now time.Time) *store.Nest {
	return &store.Nest{
		NestID:          "nst_01ARZ3NDEKTSV4RRFFQ69G5FAV",
		URL:             "https://nest.example.test",
		Name:            "Example Nest",
		SpecVersion:     "1.0.0-rc.1",
		PublicKey:       "11qYAYKxCrfVS_7TyWQHOg7hcvPapiMlrwIaaPcHURo",
		APIVersions:     []string{"v1"},
		APIBaseURL:      "https://nest.example.test/api/v1",
		GatewayVersions: []string{"1"},
		GatewayURL:      "wss://nest.example.test/gateway/v1",
		Features:        map[string]bool{"flock_registration": true},
		Tags:            []string{"community"},
		Status:          store.StatusListed,
		VerifiedAt:      now,
		LastSeenAt:      now,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
}

func TestIntegrationHealthLifecycle(t *testing.T) {
	st, pool := newIntegrationStore(t)
	ctx := context.Background()
	base := time.Now().UTC().Truncate(time.Millisecond)
	nest := integrationNest(base)
	if err := st.CreateNest(ctx, nest); err != nil {
		t.Fatalf("CreateNest: %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE nests SET next_check_at = $2 WHERE nest_id = $1`, nest.NestID, base); err != nil {
		t.Fatalf("schedule first check: %v", err)
	}

	current := base
	verifier := &switchVerifier{err: &verify.Error{Reason: verify.ReasonFetchFailed, Err: errors.New("connection refused")}}
	service := New(Options{
		Store:            st,
		Verifier:         verifier,
		Logger:           testLogger(),
		Interval:         5 * time.Minute,
		FailureThreshold: 3,
		Workers:          2,
		Clock:            func() time.Time { return current },
	})

	run := func(wantFailures int) {
		t.Helper()
		stats, err := service.RunOnce(ctx)
		if err != nil {
			t.Fatalf("RunOnce: %v", err)
		}
		if stats.Claimed != 1 || stats.Checked != 1 || stats.Failures != wantFailures {
			t.Fatalf("stats = %+v, want %d failures", stats, wantFailures)
		}
	}

	run(1)
	got, err := st.GetNest(ctx, nest.NestID)
	if err != nil {
		t.Fatalf("GetNest after failure 1: %v", err)
	}
	if got.Status != store.StatusListed || got.ConsecutiveFailures != 1 {
		t.Fatalf("after failure 1 = status %q failures %d", got.Status, got.ConsecutiveFailures)
	}
	if got.LastError == nil {
		t.Fatal("last_error was not stored")
	}
	if !got.NextCheckAt.Equal(base.Add(10 * time.Minute)) {
		t.Errorf("next_check_at = %v, want %v", got.NextCheckAt, base.Add(10*time.Minute))
	}

	current = base.Add(10 * time.Minute)
	run(1)
	current = base.Add(30 * time.Minute)
	run(1)

	got, err = st.GetNest(ctx, nest.NestID)
	if err != nil {
		t.Fatalf("GetNest after threshold: %v", err)
	}
	if got.Status != store.StatusUnreachable || got.ConsecutiveFailures != 3 {
		t.Fatalf("after threshold = status %q failures %d", got.Status, got.ConsecutiveFailures)
	}

	verifier.setError(nil)
	current = base.Add(70 * time.Minute)
	stats, err := service.RunOnce(ctx)
	if err != nil {
		t.Fatalf("RunOnce recovery: %v", err)
	}
	if stats.Successes != 1 || stats.Failures != 0 {
		t.Fatalf("recovery stats = %+v", stats)
	}

	got, err = st.GetNest(ctx, nest.NestID)
	if err != nil {
		t.Fatalf("GetNest recovered: %v", err)
	}
	if got.Status != store.StatusListed || got.ConsecutiveFailures != 0 || got.LastError != nil {
		t.Errorf("recovered state = status %q failures %d last_error %v", got.Status, got.ConsecutiveFailures, got.LastError)
	}
	if !got.VerifiedAt.Equal(current) || !got.LastSeenAt.Equal(current) {
		t.Errorf("recovered timestamps = %v %v, want %v", got.VerifiedAt, got.LastSeenAt, current)
	}
	if !got.NextCheckAt.Equal(current.Add(5 * time.Minute)) {
		t.Errorf("recovered next_check_at = %v", got.NextCheckAt)
	}

	snapshot := service.Stats()
	if snapshot.Failures != 3 || snapshot.Successes != 1 || snapshot.MarkedUnreachable != 1 || snapshot.RestoredListed != 1 {
		t.Errorf("metrics = %+v", snapshot)
	}
}
