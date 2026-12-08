# F01 — Foundation

Status: not started
Goal: create a runnable Go/Fiber flock with PostgreSQL 18, health and well-known endpoints, Docker packaging, CI, and the repo skeleton.
Prerequisites: none. This is the first chunk.
Read first: `AGENTS.md`, `docs/PLAN.md`, this file.

## Tasks (5 max)

- [ ] **Task 1 — Go module and Fiber app.** Initialize the module, create `cmd/flock`, load TOML + env config, set up `log/slog`, add request IDs, recover middleware, and graceful shutdown. Bind to a configurable host/port.
- [ ] **Task 2 — PostgreSQL and migrations.** Add a pgx v5 pool, connection retry with timeout, embedded forward-only migrations, a store interface, and the initial schema for `nests`, `nest_tags`, and `registration_challenges`. Add a `migrate` command or Make target.
- [ ] **Task 3 — Meta endpoints.** Implement `/.well-known/huginn-flock.json`, `/healthz`, and `/readyz`. Readiness must fail when PostgreSQL is unreachable. Include the flock name, API version, and feature flags in the well-known document.
- [ ] **Task 4 — Packaging.** Add a multi-stage `Dockerfile`, `compose.yaml` with PostgreSQL 18 Alpine and a persistent volume, `.env.example`, and a short deployment note covering backups, migrations, and TLS.
- [ ] **Task 5 — CI and repo skeleton.** Add a Makefile (`dev`, `test`, `lint`, `check`, `migrate`, `sync-spec`), GitHub Actions with a PostgreSQL service for tests, `README.md`, `docs/architecture.md`, `docs/security.md`, `docs/deployment.md`, `spec/` placeholder with `SPEC_VERSION`, and `git init` with the initial commit.

## Acceptance criteria

- `go run ./cmd/flock` starts, connects to PostgreSQL, and serves the well-known and health endpoints.
- `/readyz` fails when PostgreSQL is down and recovers when it returns.
- Migrations apply cleanly from an empty database and are idempotent on re-run.
- `make check` is green.
- `docker compose up -d` starts PostgreSQL and the flock; both become healthy.
- No secrets, tokens, or database dumps are committed.

## Verification

- `make check`
- `curl -fsS localhost:8081/healthz`
- `curl -fsS localhost:8081/.well-known/huginn-flock.json`
- `docker compose up -d` and re-check readiness
- `psql` confirms the initial tables and migration version

## Stop rule

Do not start F02. Update `docs/PROGRESS.md` with a complete hand-off and stop.
