# PROGRESS.md — Huginn Flock

Updated: 2026-12-08 by OpenCode (F08 hardening and release)

## Hand-off

- **Last session:** 2026-12-08 — completed F08 hardening and release: private
  Prometheus metrics, migration checksums, backup/restore scripts, search
  benchmarks and query plans, security headers, trusted-proxy support,
  rate-limit headers, OCI/Docker polish, and a release gate. F07 federation is
  explicitly deferred post-v1 because the protocol says `features.federation`
  must be `false` and defines no federation contract.
- **Current chunk:** F08 — Hardening and release. **Status: complete.** All
  non-deferred flock chunks are done. Do not start a new chunk or F07 code;
  federation is deferred until the protocol defines it.
- **Exact next task:** human release review, then tag `flock-v0.1.0` and publish
  the image using `docs/release.md`. F07 federation starts only after
  `huginn-protocol` defines the federation contract (see
  `plans/07-federation.md`).
- **Build/test:** green.
  - `make check` passes (go vet, golangci-lint v2.15.0 with 0 issues,
    `go test ./...`, build, shell syntax checks).
  - `TEST_DATABASE_URL=... make test-integration` passes against PostgreSQL 18
    (`internal/store`, `internal/health`, `internal/e2e`).
  - `TEST_DATABASE_URL=... go test -race -count=1 ./...` passes.
  - `TEST_DATABASE_URL=... make release-check` passes on a clean tree at
    `489ed9f`: check, integration, race, contract, and Docker build all green
    (version `489ed9f`, spec `1.0.0-rc.1`).
  - Contract check passes:
    `node ../protocol/scripts/contract-check.mjs --spec spec` →
    spec `1.0.0-rc.1`, 99 golden, 94 invalid, 93 schemas, manifest verified.
  - Docker build passes with version/revision build args; labels and
    `HEALTHCHECK` verified with `docker image inspect`.
  - Live smoke on the development database: metrics served only on
    `127.0.0.1:19090` while the public listener returned `404` for `/metrics`;
    security headers present; first search returned `X-RateLimit-*`, the second
    returned `429` with `Retry-After`; `/healthz` and `/readyz` are `no-store`.
  - Backup/restore was verified with the PostgreSQL 18 container client:
    a dump restored into a fresh database with 5 nests and 6 checksummed
    migrations. The host's PostgreSQL 17 `pg_dump` correctly refuses to dump a
    PostgreSQL 18 server, so use a PG18 client.
- **What works:**
  - `internal/metrics` uses `prometheus/client_golang` and exposes
    `flock_http_requests_total`, request latency, in-flight requests,
    `flock_build_info`, Go/process metrics, and health gauges. Metrics are
    disabled by default; `FLOCK_METRICS_ADDRESS` starts a separate `net/http`
    listener with `/metrics` so the public Fiber app never exposes it. Health
    gauges update every 15 seconds from `health.MetricsSnapshot`.
  - `internal/store.Migrate` adds `schema_migrations.checksum` idempotently,
    records SHA-256 for every applied migration, refuses a changed applied file,
    and backfills null checksums once with a warning.
  - `scripts/backup.sh` writes a mode-0600 custom dump to `$FLOCK_BACKUP_DIR`
    or `$HOME/flock-backups` with a temporary-file/rename flow.
    `scripts/restore.sh` requires `FLOCK_RESTORE_CONFIRM=restore` and uses
    `pg_restore --clean --if-exists --single-transaction`. `make backup` and
    `make restore` wrap them, and `make lint` runs `sh -n` on every script.
  - `internal/store/search_bench_test.go` seeds 500 listings into a disposable
    schema and benchmarks text/tag/feature/last_seen/created search. `make
    bench` runs it; `scripts/load-test.sh` wraps `hey` for a running flock.
    `docs/performance.md` contains real 10k-row `EXPLAIN (ANALYZE, BUFFERS)`
    plans and index notes.
  - Security headers are applied to every response: `X-Content-Type-Options:
    nosniff`, `X-Frame-Options: DENY`, `Referrer-Policy: no-referrer`, and a
    JSON-safe `Content-Security-Policy`.
  - Trusted proxy support is opt-in: `FLOCK_TRUST_PROXY=true` requires
    `FLOCK_TRUSTED_PROXIES` IPs/CIDRs. Only trusted peers can supply
    `X-Forwarded-For`; spoofed headers from other peers are ignored. The
    default remains direct-peer `c.IP()`.
  - Every limited route sets `X-RateLimit-Limit`, `X-RateLimit-Remaining`, and
    `X-RateLimit-Reset`; `429` also sets `Retry-After`. The limiter now exposes
    a `Decision`/`Take` API while keeping `Allow` compatible.
  - The Dockerfile has OCI title/description/version/revision/source/license
    labels, a `/readyz` `HEALTHCHECK` using `FLOCK_PORT`, and `STOPSIGNAL
    SIGTERM`. `make docker-build` passes version and revision build args.
  - `scripts/release-check.sh` / `make release-check` refuses a dirty tree and
    runs check, integration, race, contract, and Docker build. `docs/release.md`
    covers tagging, image publication, rollback, AGPL compliance, and the
    release checklist.
  - `docs/security.md`, `docs/deployment.md`, `docs/architecture.md`,
    `docs/client-api.md`, README, `.env.example`, `flock.example.toml`, and
    `compose.yaml` are updated for metrics, trusted proxies, rate-limit headers,
    migration checksums, backup/restore, and release operations.
- **What is stubbed or missing:**
  - F07 federation is deferred post-v1. v1 advertises
    `features.federation: false`; `plans/07-federation.md` lists the protocol
    work required before any peer code.
  - Distributed tracing/OTLP export is not implemented. Structured logs plus
    `X-Request-ID` provide request correlation; metrics are on the private
    listener. An OTLP exporter would be a later observability chunk.
  - Rate limits and metrics are per process. There is no shared limiter, no
    distributed health coordination, and no metrics aggregation.
  - No release tag or published image exists yet. `make release-check` is a
    gate; tagging and pushing are manual steps in `docs/release.md`.
  - The metrics listener has no authentication. It is intended for a private
    interface or firewall; never route it through the public reverse proxy.
  - Backup/restore scripts require the PostgreSQL 18 client. A host with an
    older client fails with a version mismatch; use the container client or
    install PG18.
  - No audit-log endpoint, online admin-token rotation, or automatic report
    purge exists. These were already post-F05 gaps.
  - The vendored protocol adoption/compatibility tables are stale (written
    before F02); `huginn-protocol` must refresh them.
  - The reference `huginn-client` and `huginn-nest` are not built yet; the
    flock contract is ready, but downstream adoption is a separate repo effort.
- **Traps:**
  - `FLOCK_METRICS_ADDRESS` is empty by default. When set, `/metrics` is on a
    separate listener; the public app must keep returning `404` for `/metrics`.
    Use `127.0.0.1:9090` or a private interface. `0.0.0.0` is allowed for
    containers but must be firewalled and must not be published publicly.
  - Metrics labels are method, route pattern, and status only. Never add IP,
    nest ID, token, query, or cursor labels.
  - Health gauges refresh every 15 seconds; a scrape immediately after startup
    can show zeros until the first update. That is expected.
  - `schema_migrations.checksum` is added by the migrator, not by a numbered
    migration. Existing databases are backfilled once with a warning. Never
    edit an applied migration; add a new file.
  - The backup script uses `pg_dump`; the server is PostgreSQL 18. A PG17 host
    client fails with "server version mismatch". Use the PG18 container client.
  - `restore.sh` is destructive (`--clean --if-exists --single-transaction`) and
    requires `FLOCK_RESTORE_CONFIRM=restore`. Prefer a fresh empty database.
  - `make bench` needs `TEST_DATABASE_URL` and is manual; it is not part of
    `make check`. The benchmark seeds 500 rows into a disposable schema.
  - The text-search plan can be a sequential scan for rare terms because the
    `OR` combines FTS and trigram predicates. `docs/performance.md` records
    this; do not change the search contract without a protocol/plan review.
  - `FLOCK_TRUST_PROXY` is off by default. If enabled, it requires explicit
    `FLOCK_TRUSTED_PROXIES` IPs/CIDRs. Never trust a blanket private range
    unless every address in it is a proxy.
  - Rate-limit headers are emitted by fasthttp as `X-Ratelimit-*` (HTTP header
    names are case-insensitive). `Retry-After` remains on `429`.
  - Security headers are on every response; do not remove the CSP or `nosniff`
    when adding a new route.
  - The Docker `HEALTHCHECK` uses `FLOCK_PORT` at runtime. If the container is
    run with a custom port, set `FLOCK_PORT` for the healthcheck too.
  - `make release-check` refuses a dirty tree. Commit docs before running it.
  - `make release-check` needs `TEST_DATABASE_URL`, Node with the protocol
    `npm ci` dependencies, and Docker. It is intentionally slower than
    `make check`.
  - `make check` does not run the e2e test without `TEST_DATABASE_URL`; the e2e
    package skips. Use `make test-integration` for the full flow.
  - The Prometheus client adds Go module dependencies; keep `go.mod`/`go.sum`
    pinned and run `go mod tidy` after metrics changes.
- **Commands:**
  - `docker compose up -d --build` (PostgreSQL + migrate + flock)
  - `docker compose up -d postgres` (database only)
  - `export FLOCK_DATABASE_URL='postgres://flock:flock-dev-only@localhost:5432/flock?sslmode=disable'`
  - `make migrate`, `make seed`, `make dev`, `make check`
  - `TEST_DATABASE_URL='postgres://flock:flock-dev-only@localhost:5432/flock?sslmode=disable' make test-integration`
  - `TEST_DATABASE_URL='postgres://flock:flock-dev-only@localhost:5432/flock?sslmode=disable' go test -race -count=1 ./...`
  - `TEST_DATABASE_URL='postgres://flock:flock-dev-only@localhost:5432/flock?sslmode=disable' make bench`
  - `make load-test URL=http://localhost:8081`
  - `FLOCK_METRICS_ADDRESS=127.0.0.1:19090 ./bin/flock serve` then
    `curl -fsS 127.0.0.1:19090/metrics`
  - `make backup OUT=/secure/backups`
  - `FLOCK_RESTORE_CONFIRM=restore make restore DUMP=/secure/backups/flock-YYYYmmdd-HHMMSS.dump`
  - `make docker-build VERSION=flock-v0.1.0 REVISION=$(git rev-parse --short HEAD)`
  - `TEST_DATABASE_URL=... make release-check`
  - `node ../protocol/scripts/contract-check.mjs --spec spec`
- **Open questions / protocol gaps:**
  - F07 federation needs a protocol contract: advertisement/versioning, peer
    identity/signatures, attribution/freshness, direct-registration conflict
    rules, and admin/safety controls. Do not add peer tables or flip
    `features.federation` before that.
  - OTLP/distributed tracing is deferred; request IDs correlate logs but there
    is no span exporter.
  - Metrics are operational and not part of the public OpenAPI. If a runtime
    metrics contract is ever needed, define it outside the client API.
  - The release tag name `flock-v0.1.0` is a proposal in `docs/release.md`; the
    human reviewer should confirm it before tagging.
  - The protocol adoption table still lists the flock as not adopted. The flock
    vendors `1.0.0-rc.1` and passes the contract check; protocol docs must be
    refreshed in `huginn-protocol`.
  - Downstream `huginn-nest` and `huginn-client` must vendor the RC snapshot and
    pass their own contract checks before the protocol `1.0.0` stable gate is
    satisfied. The flock side is ready.
  - F07 remains post-v1; the next product decision is whether to define
    federation in the protocol or leave v1 as independent directories.

## Current state

| Item | State |
|---|---|
| Git repository | initialized; `origin` is `github.com:n45037/huginn-flock` |
| Go module | `github.com/huginn/huginn-flock` |
| Fiber app | working |
| PostgreSQL schema | `0001_init`–`0006_admin`; `schema_migrations` now has checksums |
| Protocol snapshot | `1.0.0-rc.1`, manifest verified |
| Registry | signed challenge/register/update/delete working |
| Public search/detail | working: FTS/trigram, filters, keyset cursors |
| Health checker | working: lease claims, workers, transitions, backoff, metrics |
| Reports | working: public filing, 24-hour window, salted reporter hashes |
| Admin | working: hashed tokens, capabilities, audit, delist/relist, report queue |
| Rate limits | working: per-source fixed windows, `Retry-After`, rate-limit headers |
| Client integration | working: client guide, no-CORS policy, e2e client flow, compatibility matrix |
| Federation | deferred post-v1; blocked on protocol |
| Observability | private Prometheus listener, health gauges, structured logs |
| Migrations | forward-only with SHA-256 checksums and backfill |
| Backup/restore | scripts + runbook; PG18 client required |
| Performance | benchmarks, load script, real query plans |
| Security | headers, opt-in trusted proxies, rate-limit headers |
| Release | OCI labels, Docker healthcheck, release-check gate; tag pending |
| Docker image | builds and labels verified |
| CI | workflow present, not yet run remotely |
| Current chunk file | `plans/08-hardening-release.md` complete |
| Next | human release review and `flock-v0.1.0`; F07 only after protocol |

## Session log

### 2026-12-08 — F08 hardening and release
- Added `internal/metrics` with Prometheus request/health/build collectors and a
  separate `FLOCK_METRICS_ADDRESS` listener; public `/metrics` remains `404`.
- Added migration checksums with one-time backfill and changed-file refusal;
  tested with `fstest.MapFS`.
- Added `scripts/backup.sh`, `scripts/restore.sh`, Makefile wrappers, shell
  syntax checks, and a verified PG18 dump/restore run.
- Added search benchmarks, `make bench`, `scripts/load-test.sh`,
  `docs/performance.md`, and real 10k-row query plans.
- Added security headers, opt-in trusted proxies with IP/CIDR validation,
  `X-RateLimit-*` headers, and tests for spoofed forwarding headers.
- Added OCI labels, Docker healthcheck, `STOPSIGNAL`, `make docker-build`,
  `scripts/release-check.sh`, `make release-check`, and `docs/release.md`.
- Updated README, PLAN, architecture, security, deployment, client API, config
  examples, and compose.
- Verified `make check`, integration, race, contract, Docker build, metrics
  isolation, security headers, rate-limit headers, backup/restore, and
  benchmarks. `make release-check` passed on a clean tree at `489ed9f`.
- Commits: `09747a6` plan, `54ac355` metrics, `d16cbee` migrations/backup,
  `5c6ec66` performance, `4687bdd` security, `489ed9f` release/hand-off,
  `655dbee` release-check note.

### 2026-12-08 — F07 federation blocked
- Started F07 by reading the master plan, flock PLAN, and vendored protocol
  federation rules.
- Confirmed v1 explicitly excludes federation and requires
  `features.federation: false`; there is no peer schema, signed federation
  payload, attribution/freshness field, or conflict rule.
- Created `plans/07-federation.md` with the blocker, required protocol work,
  future tasks, and stop rule. No code or wire changes were made.
- Updated PLAN and PROGRESS to mark F07 blocked and record the product decision:
  defer F07 as post-v1 and proceed to F08, or open a protocol federation chunk
  first.

### 2026-12-08 — F06 client integration
- Added `plans/06-client-integration.md` with the client publication, HTTP
  surface, e2e, compatibility, and hand-off tasks.
- Added `docs/client-api.md`: OpenAPI links, well-known and health flow, search
  and detail examples from the golden fixtures, headers/errors/retries, cursor
  rules, trust verification, and the no-CORS decision.
- Added `internal/e2e` with a disposable PostgreSQL schema, a fake loopback nest
  serving `/.well-known/huginn`, the real SSRF-safe verifier, real registry and
  search services, and the real Fiber app. The test covers challenge → signed
  register → filtered search → detail, unknown and delisted visibility.
- Added `internal/http` tests for the public discovery surface, no cookies, no
  CORS headers, the spec header, and cache policy; `/healthz` and `/readyz` now
  return `Cache-Control: no-store`.
- Added `docs/compatibility.md` with the current versions, accepted nest
  versions, client rules, consumer matrix, upgrade rules, and the known stale
  adoption tables in the immutable snapshot.
- Updated `Makefile`, README, architecture, deployment, and PLAN docs.
- Verified `make check`, the PostgreSQL integration suite including e2e, the
  race suite, the contract check, and a live health/well-known/search/detail/
  delisted smoke on port 18081.
- Commits: `761851e` plan, `8e86b62` client guide, `dfb2179` HTTP surface,
  `f16a1dc` e2e, `d3623e2` compatibility, plus this docs/hand-off commit.

### 2026-12-08 — F05 admin and moderation
- Added `0006_admin` (`admin_tokens`, `admin_audit`, `reports`, report/audit
  indexes, admin listing order index) and the store methods for token sync,
  report creation/listing/status updates, admin listing, and atomic moderation
  with audit.
- Added configuration for TOML/env admin tokens, the report hash salt, and
  per-source rate limits; startup hashes tokens, upserts by digest, and revokes
  tokens removed from configuration.
- Added constant-time admin authentication with `admin` and `read_only`
  capabilities, report validation and salted HMAC reporter hashing, admin list
  cursors, delist/relist with asynchronous health scheduling, and report status
  transitions.
- Added the public report endpoint, all four admin endpoints, bearer
  authentication with 401/403, no-store responses, `features.reports=true`, and
  the `409` relist URL-conflict behavior.
- Added the bounded in-memory fixed-window limiter and wired it to registration,
  search/detail, reports per source and per listing, and admin before auth.
- Wrote ADR-0006 and updated architecture, security, deployment, README,
  `.env.example`, `flock.example.toml`, compose, and PLAN docs.
- Verified `make check`, the PostgreSQL integration suite, the race suite, the
  contract check, and a live smoke covering reports, duplicate windows, admin
  auth, audit rows, delist/relist, URL conflicts, and 429 responses.
- Commits: `572805e` schema/tokens/auth, `e924902` public reports, `e3ef869`
  moderation API/audit, `0b33ebd` rate limits, plus this docs/hand-off commit.

### 2026-12-08 — F04 search
- Added `0004_search` (`pg_trgm`, generated weighted `search_vector`, FTS,
  trigram, feature, API version, tag, and keyset indexes) and
  `0005_search_last_seen` (backfill plus `NOT NULL` observation timestamps).
- Added parameterized `SearchNests` and `GetPublicNest` store methods with
  delisted exclusion, ANDed filters, three keyset orders, `limit + 1` probing,
  and batched tag hydration, with PostgreSQL injection/ordering/visibility
  tests.
- Added `internal/search`: normalization, filter fingerprinting, 24-hour
  base64url cursors, forward-only pages, and `Get`, with unit tests for cursor
  binding, expiry, malformed input, and parameters.
- Added public `GET /api/v1/nests` and `GET /api/v1/nests/{nest_id}`, full query
  validation, the shared page envelope, golden-fixture checks, and service
  wiring in `main`.
- Added the development seed script and `make seed`, empty-state coverage,
  ADR-0005, and architecture/security/deployment/README updates.
- Verified `make check`, the PostgreSQL integration suite, the race suite, the
  contract check, and live list/detail/pagination/injection smoke tests.
- Commits: `8262483` plan, `869354a` schema/store, `8529d52` search service,
  `01b4ce6` HTTP routes, `9f729d4` docs/seed, `b949aa9` ordering/filter fix,
  plus this hand-off.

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
