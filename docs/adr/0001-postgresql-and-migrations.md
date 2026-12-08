# ADR-0001: PostgreSQL 18, pgx v5, and forward-only migrations

Status: accepted
Date: 2026-12-08

## Context

The flock stores public nest listings, single-use registration challenges,
reports, admin audit entries, and (later) federation peer state. It has no
local message or media storage. The repository contract fixes PostgreSQL 18 as
the only datastore and requires forward-only migrations that can be backed up
before destructive changes.

## Decision

- Use PostgreSQL 18 (Alpine image in compose and CI).
- Use `pgx/v5` through a `pgxpool` pool. Handlers depend on store methods, not
  on pgx types.
- Keep migrations as embedded `.sql` files in `migrations/`, exposed through
  `migrations.FS`.
- Apply migrations with the small in-repo migrator in `internal/store`:
  - acquire a PostgreSQL advisory lock so replicas cannot race;
  - create `schema_migrations` if needed;
  - apply unapplied files in lexical order, one transaction per file;
  - record each version only after its SQL and insert commit.
- Run migrations explicitly (`flock migrate` or `make migrate`). The server
  does not auto-migrate.
- Never edit an applied migration. Add a new file instead. Take a database
  backup before destructive SQL.

## Consequences

- Deployments must run `flock migrate` before starting a new version. Compose
  chains the two commands.
- Re-running migrations is safe and cheap.
- There is no down migration path. Restoring a backup is the rollback plan.
- A future schema change that needs a lock or long backfill must be split into
  expand/contract migrations to keep startup safe.
