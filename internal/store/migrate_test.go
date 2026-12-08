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
	"log/slog"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/huginn/huginn-flock/migrations"
)

// TestMigrate is an integration test. Set TEST_DATABASE_URL to a disposable
// PostgreSQL 18 database to run it; CI provides one.
func TestMigrate(t *testing.T) {
	pool := newTestPool(t)
	ctx := context.Background()
	logger := slog.New(slog.NewTextHandler(testWriter{t}, &slog.HandlerOptions{Level: slog.LevelDebug}))

	applied, err := Migrate(ctx, pool, migrations.FS, logger)
	if err != nil {
		t.Fatalf("first migrate: %v", err)
	}
	if applied < 1 {
		t.Fatalf("applied = %d, want at least 1", applied)
	}

	appliedAgain, err := Migrate(ctx, pool, migrations.FS, logger)
	if err != nil {
		t.Fatalf("second migrate: %v", err)
	}
	if appliedAgain != 0 {
		t.Fatalf("second run applied = %d, want 0", appliedAgain)
	}

	for _, table := range []string{"nests", "nest_tags", "registration_challenges", "schema_migrations"} {
		var exists bool
		if err := pool.QueryRow(ctx, "SELECT to_regclass($1) IS NOT NULL", table).Scan(&exists); err != nil {
			t.Fatalf("check table %s: %v", table, err)
		}
		if !exists {
			t.Errorf("table %s was not created", table)
		}
	}

	for _, column := range []string{
		"spec_version", "api_base_url", "gateway_url", "features",
		"limits", "software", "verified_at", "last_seen_at",
		"consecutive_failures", "last_error",
	} {
		var exists bool
		if err := pool.QueryRow(ctx,
			`SELECT EXISTS (
				SELECT 1 FROM information_schema.columns
				WHERE table_schema = current_schema() AND table_name = 'nests' AND column_name = $1
			)`, column,
		).Scan(&exists); err != nil {
			t.Fatalf("check column %s: %v", column, err)
		}
		if !exists {
			t.Errorf("nests.%s was not created", column)
		}
	}

	for _, column := range []string{"action", "url"} {
		var exists bool
		if err := pool.QueryRow(ctx,
			`SELECT EXISTS (
				SELECT 1 FROM information_schema.columns
				WHERE table_schema = current_schema() AND table_name = 'registration_challenges' AND column_name = $1
			)`, column,
		).Scan(&exists); err != nil {
			t.Fatalf("check challenge column %s: %v", column, err)
		}
		if !exists {
			t.Errorf("registration_challenges.%s was not created", column)
		}
	}

	var versions int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM schema_migrations").Scan(&versions); err != nil {
		t.Fatalf("count migrations: %v", err)
	}
	if versions != applied {
		t.Errorf("schema_migrations = %d, want %d", versions, applied)
	}
}

func TestMigrateChecksumProtectsAppliedFiles(t *testing.T) {
	ctx := context.Background()
	logger := slog.New(slog.NewTextHandler(testWriter{t}, &slog.HandlerOptions{Level: slog.LevelDebug}))

	t.Run("changed migration fails", func(t *testing.T) {
		pool := newTestPool(t)
		fsys := fstest.MapFS{
			"0001_checksum.sql": &fstest.MapFile{
				Data: []byte("CREATE TABLE checksum_probe (id INTEGER);"),
			},
		}
		applied, err := Migrate(ctx, pool, fsys, logger)
		if err != nil {
			t.Fatalf("first migrate: %v", err)
		}
		if applied != 1 {
			t.Fatalf("applied = %d, want 1", applied)
		}

		fsys["0001_checksum.sql"].Data = []byte("CREATE TABLE checksum_probe (id BIGINT);")
		if _, err := Migrate(ctx, pool, fsys, logger); err == nil ||
			!strings.Contains(err.Error(), "changed after it was applied") {
			t.Fatalf("changed migration error = %v, want checksum mismatch", err)
		}
	})

	t.Run("null checksum is backfilled once", func(t *testing.T) {
		pool := newTestPool(t)
		fsys := fstest.MapFS{
			"0001_checksum.sql": &fstest.MapFile{
				Data: []byte("CREATE TABLE checksum_probe (id INTEGER);"),
			},
		}
		if _, err := Migrate(ctx, pool, fsys, logger); err != nil {
			t.Fatalf("first migrate: %v", err)
		}
		if _, err := pool.Exec(ctx,
			"UPDATE schema_migrations SET checksum = NULL WHERE version = '0001_checksum'",
		); err != nil {
			t.Fatalf("clear checksum: %v", err)
		}

		applied, err := Migrate(ctx, pool, fsys, logger)
		if err != nil {
			t.Fatalf("backfill migrate: %v", err)
		}
		if applied != 0 {
			t.Fatalf("backfill applied = %d, want 0", applied)
		}
		var checksum []byte
		if err := pool.QueryRow(ctx,
			"SELECT checksum FROM schema_migrations WHERE version = '0001_checksum'",
		).Scan(&checksum); err != nil {
			t.Fatalf("read checksum: %v", err)
		}
		if len(checksum) == 0 {
			t.Fatal("checksum was not backfilled")
		}
	})
}
