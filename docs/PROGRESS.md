# PROGRESS.md — Huginn Flock

Updated: 2026-12-08 by OpenCode (F01 foundation)

## Hand-off

- **Last session:** 2026-12-08 — implemented F01 foundation end to end.
- **Current chunk:** F01 — Foundation. **Status: complete.** Do not start F02 until a new session is instructed.
- **Next chunk:** F02 — Registry. Its file `plans/02-registry.md` is not materialized yet; materialize it from the master plan before coding.
- **Build/test:** `make check` is green (go vet, golangci-lint v2.15.0 with 0 issues, `go test ./...`, build). `make test-integration` passed against PostgreSQL 18. Docker compose smoke test passed (PostgreSQL healthy, migrate exited 0, flock healthy, `/readyz` ready).
- **What works:**
  - `flock serve`, `flock migrate`, `flock version`; graceful SIGTERM shutdown.
  - TOML + `FLOCK_*` config with validation; defaults and docs in `flock.example.toml` / `.env.example`.
  - Fiber v3.7 app with request IDs, structured request logs, panic recovery, JSON errors, throttled body limit.
  - pgx v5 pool with retry until `db_connect_timeout`; `Ping` for readiness.
  - Embedded forward-only migrations under an advisory lock; initial `nests`, `nest_tags`, `registration_challenges`, `schema_migrations` tables.
  - `GET /healthz`, `GET /readyz` (fails when PostgreSQL is unreachable and recovers), `GET /.well-known/huginn-flock.json`.
  - Multi-stage Dockerfile (non-root runtime), `compose.yaml` with PostgreSQL 18 Alpine, one-shot `migrate` service, persistent volume, health checks.
  - Makefile targets, GitHub Actions CI with a PostgreSQL 18 service, architecture/security/deployment docs, ADR-0001.
- **What is stubbed/broken:**
  - No registration, challenge issuance, well-known verification, health checker, search, admin, reports, or federation. Feature flags in the well-known document are all `false`.
  - `spec/` is an empty placeholder; `SPEC_VERSION` is `unreleased`. `make sync-spec` intentionally fails until `huginn-protocol` P01 publishes `SPEC_VERSION`.
  - The well-known document shape (`name`, `api_version`, `features`) is provisional pending protocol P05.
  - No rate limiting yet (planned F02/F05).
  - No git remote is configured; commits are local only.
- **Next task:** materialize `plans/02-registry.md`, then start F02 task 1. F02 must first resolve the challenge-binding gap below.
- **Traps:**
  - PostgreSQL 18's official image stores data at `/var/lib/postgresql/<major>/docker`; the compose volume mounts `/var/lib/postgresql`, not `/var/lib/postgresql/data`.
  - `.gitignore` ignores `.env.*` but explicitly un-ignores `.env.example`. Never commit a real `.env` or `flock.toml`.
  - `golangci-lint` is v2; config lives in `.golangci.yml`. Run `make tools` if it is missing.
  - `make check` runs migrations tests only when `TEST_DATABASE_URL` is set; otherwise that test skips. CI sets it.
  - The compose `migrate` service is one-shot; `docker compose up -d` waits for it to complete before starting flock. Re-running `up` recreates it.
  - The flock binary does not auto-migrate. Always run `flock migrate`/`make migrate` before `serve`.
  - Every future outbound fetch must use the SSRF-safe client, never raw `http.Get`.
  - Verify signatures before any database write.
  - Store only public nest metadata.
  - Import the HTTP package as `flockhttp` because its package name is `http`.
- **Commands:**
  - `docker compose up -d --build` (PostgreSQL + migrate + flock)
  - `docker compose up -d postgres` (database only)
  - `export FLOCK_DATABASE_URL='postgres://flock:flock-dev-only@localhost:5432/flock?sslmode=disable'`
  - `make migrate`, `make dev`, `make check`, `make test-integration`
  - `TEST_DATABASE_URL='postgres://flock:flock-dev-only@localhost:5432/flock?sslmode=disable' make test-integration`
  - `curl -fsS localhost:8081/healthz`, `/readyz`, `/.well-known/huginn-flock.json`
- **Open questions / protocol gaps:**
  - Flock well-known document field names and shape are unconfirmed; protocol P05 owns the flock OpenAPI spec. Do not treat the current shape as stable.
  - Registration challenge binding: `docs/PLAN.md` lists `registration_challenges` columns without `public_key`. F02 must decide whether to bind a challenge to the requesting public key (requires a forward migration) or rely on the signed payload.
  - Final canonical registration payload bytes must come from `huginn-protocol`; do not invent them in F02.
  - Initial health-check interval/failure thresholds are not chosen.

## Current state

| Item | State |
|---|---|
| Git repository | initialized, local commits only |
| Go module | `github.com/huginn/huginn-flock` |
| Fiber app | working |
| PostgreSQL schema | `0001_init` applied |
| Protocol snapshot | placeholder, `SPEC_VERSION=unreleased` |
| Docker image | working |
| CI | workflow present, not yet run remotely |
| First chunk file | `plans/01-foundation.md` complete |
| Next chunk file | `plans/02-registry.md` not materialized |

## Session log

### 2026-12-08 — F01 foundation
- Bootstrapped the Go module, Fiber app, config, slog logging, request IDs, recovery, and graceful shutdown.
- Added pgx pool with connection retry, embedded forward-only migrator with advisory lock, and the initial schema.
- Added health/readiness/well-known endpoints with tests.
- Added Dockerfile, compose stack (PostgreSQL 18 Alpine), env example, and deployment notes.
- Added Makefile, golangci-lint config, GitHub Actions CI, README, architecture/security docs, ADR-0001, and the spec placeholder.
- Verified `make check`, integration migrations against PostgreSQL 18, readiness failure/recovery, and the compose stack.
- Commits: `504d84b` bootstrap, `2fb1160` store/migrations, `94f9456` endpoint tests, `3da637b` packaging, `e42e761` tooling/CI/docs.

### 2026-12-08 — bootstrap docs
- Wrote `AGENTS.md`, `docs/PLAN.md`, `docs/PROGRESS.md`, and `plans/01-foundation.md`.
- No code, tests, or commits.

### 2026-12-08 — license headers
- Removed the AGPL "How to Apply" appendix from `LICENSE`; the file now carries the project notice and the AGPL terms only.
- Added the AGPL-3.0-or-later header to every Go, SQL, shell, Makefile, and Dockerfile source file. The change to `migrations/0001_init.sql` is comment-only; the migration body is unchanged.
- Documented the header requirement in `AGENTS.md` and added it to the definition of done.
- Verified `make check` is green after the change.
