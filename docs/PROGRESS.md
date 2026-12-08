# PROGRESS.md — Huginn Flock

Updated: 2026-12-08 by OpenCode (F03 health)

## Hand-off

- **Last session:** 2026-12-08 — implemented F03 health checking end to end and
  verified it against PostgreSQL and a live loopback nest.
- **Current chunk:** F03 — Health checker. **Status: complete.** Do not start
  F04 in this session.
- **Next chunk:** F04 — Search. `plans/04-search.md` is **not materialized**;
  materialize it from the master plan before coding. Start with the public
  `GET /api/v1/nests` list and `GET /api/v1/nests/{nest_id}` detail using the
  RC list/detail rules in `spec/docs/flock.md` section 8.
- **Build/test:** green.
  - `make check` passes (go vet, golangci-lint v2.15.0 with 0 issues,
    `go test ./...`, build).
  - `TEST_DATABASE_URL=... make test-integration` passes against PostgreSQL 18;
    the target now runs every test in `internal/store` and `internal/health`
    with `-count=1`.
  - `TEST_DATABASE_URL=... go test -race -count=1 ./...` passes.
  - Contract check passes:
    `node ../protocol/scripts/contract-check.mjs --spec spec` →
    spec `1.0.0-rc.1`, 99 golden, 94 invalid, 93 schemas, manifest verified.
  - Live smoke passed against a temporary PostgreSQL database and a loopback
    HTTP nest: well-known advertises the configured 2000 ms interval, a healthy
    listing stays `listed` with `last_seen_at` refreshed, three consecutive
    failed checks move it to `unreachable` with `consecutive_failures = 3`, and
    one success after restarting the nest restores `listed` with failures reset.
    The temporary script is not committed.
- **What works:**
  - Migration `0003_health` adds `nests.next_check_at` (default `now()`) and
    `nests_health_due_idx` on `next_check_at` for non-delisted rows. Existing
    listings become due immediately when it is applied.
  - `internal/store/health.go` adds:
    - `ClaimDueNests(now, limit, lease)` with `FOR UPDATE SKIP LOCKED`; it
      leases records by moving `next_check_at` forward and returns ID, canonical
      URL, public key, status, and failure count.
    - `RecordHealthSuccess` refreshes `verified_at`/`last_seen_at`, clears the
      failure state, restores `listed`, and schedules the next check.
    - `RecordHealthFailure` increments failures, stores a 500-character bounded
      `last_error`, moves non-delisted records to `unreachable` at the threshold,
      and schedules the next backoff check. The SQL case expression always
      preserves `delisted` even when an admin delists during a check.
    - `TriggerNestCheck` makes a listed or unreachable record due immediately and
      returns `ErrNotFound` for unknown/delisted records.
  - `internal/health` adds a ticker plus bounded worker pool. Every check calls
    `internal/verify.Verify` with the stored nest ID, canonical URL, and public
    key; it never opens a raw HTTP connection. A full batch is drained without
    waiting for the next tick.
  - Failure backoff is `2x`, `4x`, then `8x` the base interval, capped at 24
    hours and never shorter than the base interval. One success returns to the
    base interval. The protocol default failure threshold is 3 and is
    configurable from 1 to 10.
  - In-process metrics cover cycles, cycle errors, claimed records, checks,
    successes, failures, `listed → unreachable` transitions,
    `unreachable → listed` transitions, average/max latency, and claimed queue
    depth. Each non-empty cycle logs a structured summary; per-nest failures log
    the nest ID, status, failure count, next check time, and fetch error.
  - `health.Service.CheckNow(ctx, nestID)` performs an immediate check and is
    the seam for F05 admin relisting. It returns `ErrNotFound` for unknown and
    delisted records. There is no HTTP route for it in F03.
  - Configuration adds `health_check_workers` (default 4, 1–64) and
    `health_failure_threshold` (default 3, 1–10), with `FLOCK_*` environment
    overrides, TOML examples, `.env.example`, and compose passthrough.
  - `serve` starts the checker with the server context and waits for it to stop
    after Fiber shuts down, before the database pool closes. The advertised
    `limits.health_check_interval_ms` remains the base interval.
  - `make test-integration` now runs the store and health integration suites
    instead of only the migration test.
  - ADR-0004 records scheduling, leasing, transitions, backoff, metrics, and the
    admin-trigger boundary. Architecture, security, deployment, README, and PLAN
    docs are updated.
- **What is stubbed or missing:**
  - No public `GET /api/v1/nests` list/detail yet; that is F04. A registered
    listing can only be inspected through the database or logs right now.
  - No authenticated admin route to trigger an immediate re-check. The
    `CheckNow` and `TriggerNestCheck` seams exist; F05 owns the HTTP surface and
    audit entry.
  - No metrics endpoint; counters are process-local and logged. F08 owns
    observability/export.
  - Reports, admin moderation, audit, per-source rate limiting, and search are
    not implemented. `features.reports` is `false`; `features.federation` is
    `false`.
  - No federation (F07) and no git remote; commits are local only.
  - No `last_checked_at` column and no per-check history. Only the latest
    failure state, observation timestamps, and counters are stored.
  - Health checks compare identity and schema, not the full metadata snapshot
    (name, description, tags, limits). The listing snapshot stays as registered
    until a signed update replaces it. This matches the protocol's identity
    requirement; revisit only if the protocol defines metadata drift behavior.
  - Health checking is at-least-once: a crash after a successful fetch but
    before recording the result causes another check after the lease. Checks are
    read-only against the nest.
- **Next task:** materialize `plans/04-search.md`, then start F04 task 1.
  F04 should:
  - add FTS/trigram indexes and a search store that filters
    `status <> 'delisted'` while returning both `listed` and `unreachable`;
  - add `GET /api/v1/nests` with `q`, repeatable `tag` and `feature`,
    `api_version`, `sort` (`name`/`last_seen`/`created`), `limit`, and opaque
    cursor pagination;
  - add `GET /api/v1/nests/{nest_id}` with `404` for unknown/delisted;
  - keep queries parameterized, define cursor binding/expiry and
    `400 invalid_cursor`, and test relevance, injection, and pagination;
  - add empty states and a seed script with sample nests;
  - respect the public visibility rules already recorded in this hand-off.
- **Traps:**
  - PostgreSQL 18's official image stores data at
    `/var/lib/postgresql/<major>/docker`; the compose volume mounts
    `/var/lib/postgresql`, not `/var/lib/postgresql/data`.
  - `.gitignore` ignores `.env.*` but explicitly un-ignores `.env.example`.
    Never commit a real `.env` or `flock.toml`.
  - `golangci-lint` is v2; config lives in `.golangci.yml`. Run `make tools` if
    it is missing.
  - `make check` runs the PostgreSQL tests only when `TEST_DATABASE_URL` is set;
    otherwise the store/health integration tests skip. CI sets it.
  - `make test-integration` requires `TEST_DATABASE_URL` and now runs
    `internal/store` plus `internal/health` with `-count=1`. Each test creates
    and drops a temporary schema.
  - The compose `migrate` service is one-shot; `docker compose up -d` waits for
    it to complete before starting flock. The flock binary does not auto-migrate.
  - Always run `flock migrate` before `serve`; `0003_health` must be applied or
    every health cycle fails on the missing `next_check_at` column.
  - `ClaimDueNests` leases a record by moving `next_check_at` forward before the
    fetch. Do not reset it in health code; `RecordHealthSuccess` /
    `RecordHealthFailure` set the real next interval. A crashed worker's lease
    expires (default 30 seconds) and the record becomes due again.
  - Tests that use a frozen clock must force `next_check_at` explicitly after
    inserting a row: the migration default is database `now()`, which is later
    than a test clock captured before the insert.
  - `RecordHealthFailure` compares `consecutive_failures + 1` (the new value)
    against the threshold; the returned `consecutive_failures` is also the new
    value. The `CASE` preserves `delisted`; do not simplify it.
  - `CheckNow` returns `ErrNotFound` for delisted records so it cannot reveal or
    resurrect a hidden listing. F05 must set the record to `listed` before
    invoking relist semantics.
  - Health checks must use `internal/verify`, never raw HTTP. `verify.Verify`
    enforces schema, identity, SSRF policy, redirects, deadlines, and body caps.
  - The advertised `health_check_interval_ms` is the base interval, not the
    failure backoff. Backoff is 2x/4x/8x capped at 24 hours.
  - `health_check_workers` is bounded 1–64 and `health_failure_threshold` 1–10.
    The protocol default threshold of 3 is part of v1 behavior.
  - Public search/detail queries must filter `status <> 'delisted'`; store
    `GetNest` returns every status for registry, health, and admin use.
  - Status values are `listed`, `unreachable`, `delisted`.
  - Every outbound fetch must use `internal/verify`, never raw `http.Get`.
  - Never hand-edit `spec/`. Fix `huginn-protocol`, run `make sync-spec`.
    `internal/protocol/version_test.go` fails if `SPEC_VERSION` or the
    `manifest.json` SHA-256 in `spec/SPEC_SOURCE` drifts.
  - Canonical signing bytes are exactly
    `huginn-flock-v1\n{action}\n{nest_id}\n{url}\n{challenge}\n{timestamp}`
    with LF separators and no trailing newline.
  - Challenges are SHA-256 hashed at rest. Never log or store the plaintext.
  - Never rewrite a signed URL. Reject non-canonical input instead.
  - `internal/verify` dials validated IPs and re-checks redirects. Loopback
    addresses are allowed only through `AllowLoopbackAddresses`, which `main`
    wires to the development-only `allow_loopback_http` config.
  - `FLOCK_ALLOW_LOOPBACK_HTTP=true` must never be used in production;
    `FLOCK_ENV=production` rejects it.
  - Key rotation must happen in place. Do not remove the URL+key change guard
    in `registry.Update`; it prevents listing hijack.
  - Delisted rules: register returns `409 conflict`, update returns `404`, owner
    delete returns `409`. The active-URL unique index excludes `delisted`, so a
    new nest may register that URL. F05 relisting must handle the case where
    the delisted record's URL is now held by another active listing.
  - JSONB values are passed to pgx as `[]byte` (raw JSON) and scanned into
    `[]byte`. Do not pass a Go struct directly to a JSONB parameter.
  - The shared error envelope always includes `details` (`null` when empty).
    Do not add a second error shape.
  - The API JSON limit is 64 KiB even though Fiber's global body limit is 1 MiB.
  - Fiber returns 405 for a known path with the wrong method; the error handler
    maps it to `method_not_allowed`.
  - `Huginn-Spec-Version` is set in middleware before the request ID middleware,
    so it is present on errors as well.
  - Import the HTTP package as `flockhttp` because its package name is `http`.
  - Health log timestamps are local; `next_check_at` values in logs are UTC
    (`timestamptz`). Do not compare them as strings.
- **Commands:**
  - `docker compose up -d --build` (PostgreSQL + migrate + flock)
  - `docker compose up -d postgres` (database only)
  - `docker compose exec -T postgres psql -U flock -d flock`
  - `export FLOCK_DATABASE_URL='postgres://flock:flock-dev-only@localhost:5432/flock?sslmode=disable'`
  - `make migrate`, `make dev`, `make check`
  - `TEST_DATABASE_URL='postgres://flock:flock-dev-only@localhost:5432/flock?sslmode=disable' make test-integration`
  - `TEST_DATABASE_URL='postgres://flock:flock-dev-only@localhost:5432/flock?sslmode=disable' go test -race -count=1 ./...`
  - `node ../protocol/scripts/contract-check.mjs --spec spec`
  - `shasum -a 256 spec/manifest.json` (must match `spec/SPEC_SOURCE`)
  - `curl -fsS localhost:8081/healthz`, `/readyz`,
    `/.well-known/huginn-flock.json`
  - Manual immediate health check before F05:
    `UPDATE nests SET next_check_at = now() WHERE nest_id = 'nst_...';`
- **Open questions / protocol gaps:**
  - Admin relist in F05 must choose between `TriggerNestCheck` (schedule for the
    next poll) and `CheckNow` (synchronous check before responding). The
    protocol says relisting “schedules a health check”; prefer the trigger or an
    async check so the admin response is not blocked by a 5-second fetch.
  - The protocol does not define `last_error`, retry backoff, or metrics.
    Current behavior is documented in ADR-0004 and remains internal.
  - Health checks validate identity and schema but do not replace the listing
    snapshot when non-identity metadata drifts. Confirm whether a later protocol
    revision wants drift handling; do not silently rewrite a signed snapshot.
  - `features.flock_registration = false`: the protocol requires `public_key`
    when true but does not say a flock must refuse registration when false. The
    implementation accepts it only when a matching key is present. Confirm or
    record a decision in a later chunk.
  - Atomic URL+key moves are not defined. ADR-0002 forbids changing both in one
    signed action; two updates are required. Revisit only if the protocol adds
    an explicit rule.
  - Public search/detail visibility of `unreachable` is defined by the protocol
    and must be implemented in F04, not “fixed” by hiding those records.
  - No per-source rate limiting yet; F05 owns it. The current 429 only covers
    too many live challenges per nest.
  - No git remote; local commits only.

## Current state

| Item | State |
|---|---|
| Git repository | initialized, local commits only |
| Go module | `github.com/huginn/huginn-flock` |
| Fiber app | working |
| PostgreSQL schema | `0001_init`, `0002_registry`, `0003_health` |
| Protocol snapshot | `1.0.0-rc.1`, manifest verified |
| Registry | signed challenge/register/update/delete working |
| Public search/detail | not implemented (F04) |
| Health checker | working: lease claims, workers, transitions, backoff, metrics |
| Reports/admin | not implemented (F05) |
| Docker image | working |
| CI | workflow present, not yet run remotely |
| Current chunk file | `plans/03-health.md` complete |
| Next chunk file | `plans/04-search.md` not materialized |

## Session log

### 2026-12-08 — F03 health checker
- Added `0003_health` (`next_check_at`, due index), leased `FOR UPDATE SKIP
  LOCKED` claims, success/failure recording with threshold transitions,
  bounded errors, delisted immutability, and immediate-trigger store methods,
  with PostgreSQL integration tests.
- Added `internal/health`: ticker, worker pool, batch draining, verify-only
  checks, 2x/4x/8x backoff capped at 24 hours, in-process metrics, structured
  cycle/failure logs, and `CheckNow` for F05 relisting.
- Added worker-count and failure-threshold configuration, lifecycle wiring that
  drains the checker before closing PostgreSQL, compose/env/TOML examples, and
  a broader `make test-integration` target.
- Added a real-store health lifecycle integration test; covered flaky, offline,
  recovered, delisted, claim-lease, error-bound, and trigger behavior.
- Wrote ADR-0004 and updated architecture, security, deployment, README, and
  PLAN docs. Verified `make check`, the race suite with PostgreSQL, the contract
  check, and a live healthy/offline/recovered smoke test.
- Commits: `548f875` schema/store, `f8b6784` health service, `ec3d356`
  configuration/lifecycle, `1d86380` docs/integration, plus this hand-off.

### 2026-12-08 — F02 registry
- Vendored the full `huginn-protocol` `1.0.0-rc.1` snapshot, recorded the
  source and manifest hash, added the full-snapshot sync script, and adopted the
  RC well-known document, shared error envelope, and spec-version header.
- Added canonical nest URL validation and the SSRF-safe well-known client with
  DNS/IP filtering, redirect re-validation, deadlines, size caps, and schema
  checks.
- Added `0002_registry`, ULID generation, listing/challenge store methods, and
  migration/store integration tests.
- Added the signed registry service with hashed single-use challenges, exact
  canonical bytes, Ed25519 verification before consumption, timestamp windows,
  register/update/delete semantics, key rotation, and the URL-hijack guard.
- Wired the HTTP registry routes and added handler/error-envelope/golden-fixture
  tests. Added ADR-0002 and ADR-0003.
- Verified `make check`, PostgreSQL integration tests, the protocol contract
  check, and an end-to-end signed register/update/delete smoke test.
- Commits: `effec0b` snapshot/well-known, `3f24ec5` URL/SSRF client,
  `b692539` schema/store, `d81c9f5` signed registry, plus this docs/hand-off
  commit.

### 2026-12-08 — F01 foundation
- Bootstrapped the Go module, Fiber app, config, slog logging, request IDs,
  recovery, and graceful shutdown.
- Added pgx pool with connection retry, embedded forward-only migrator with
  advisory lock, and the initial schema.
- Added health/readiness/well-known endpoints with tests.
- Added Dockerfile, compose stack (PostgreSQL 18 Alpine), env example, and
  deployment notes.
- Added Makefile, golangci-lint config, GitHub Actions CI, README,
  architecture/security docs, ADR-0001, and the spec placeholder.
- Verified `make check`, integration migrations against PostgreSQL 18,
  readiness failure/recovery, and the compose stack.
- Commits: `504d84b` bootstrap, `2fb1160` store/migrations, `94f9456` endpoint
  tests, `3da637b` packaging, `e42e761` tooling/CI/docs.

### 2026-12-08 — bootstrap docs
- Wrote `AGENTS.md`, `docs/PLAN.md`, `docs/PROGRESS.md`, and
  `plans/01-foundation.md`.
- No code, tests, or commits.

### 2026-12-08 — license headers
- Removed the AGPL "How to Apply" appendix from `LICENSE`; the file now carries
  the project notice and the AGPL terms only.
- Added the AGPL-3.0-or-later header to every Go, SQL, shell, Makefile, and
  Dockerfile source file. The change to `migrations/0001_init.sql` is
  comment-only; the migration body is unchanged.
- Documented the header requirement in `AGENTS.md` and added it to the
  definition of done.
- Verified `make check` is green after the change.
