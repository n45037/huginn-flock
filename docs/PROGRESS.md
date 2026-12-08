# PROGRESS.md — Huginn Flock

Updated: 2026-12-08 by OpenCode (F05 admin and moderation)

## Hand-off

- **Last session:** 2026-12-08 — implemented F05 admin and moderation end to
  end and verified it against PostgreSQL and live HTTP.
- **Current chunk:** F05 — Admin and moderation. **Status: complete.** Do not
  start F06 in this session.
- **Next chunk:** F06 — Client integration. `plans/06-client-integration.md` is
  **not materialized**; materialize it from the master plan before coding.
  F06 owns publishing the OpenAPI/examples, any CORS/health needs for the
  native client, an end-to-end register → search → fetch flow, and a
  compatibility matrix with nest versions.
- **Build/test:** green.
  - `make check` passes (go vet, golangci-lint v2.15.0 with 0 issues,
    `go test ./...`, build).
  - `TEST_DATABASE_URL=... make test-integration` passes against PostgreSQL 18
    (`internal/store` and `internal/health`).
  - `TEST_DATABASE_URL=... go test -race -count=1 ./...` passes.
  - Contract check passes:
    `node ../protocol/scripts/contract-check.mjs --spec spec` →
    spec `1.0.0-rc.1`, 99 golden, 94 invalid, 93 schemas, manifest verified.
  - Live smoke passed on a migrated and seeded development database:
    `features.reports=true`; public report `201` with no reporter hash;
    duplicate report `429` with `Retry-After: 86400`; unknown and delisted
    listings `404`; malformed reason `400`; admin without/wrong token `401`
    with `no-store`; admin list returns all statuses including delisted; admin
    report list and resolve/reopen work; delist returns `200` and public detail
    becomes `404`; relist restores `200`; relisting a URL held by another active
    listing returns `409` with no audit row; removing the holder and relisting
    succeeds; audit rows contain token IDs and reasons; relist sets
    `next_check_at` near now; admin and registration limiters return `429`
    with `Retry-After`.
- **What works:**
  - Migration `0006_admin` adds:
    - `admin_tokens` (`id`, 32-byte SHA-256 `token_hash` unique, `label`,
      `capabilities`, `created_at`, `revoked_at`);
    - `admin_audit` (`id`, `actor`, `action`, `target`, JSONB `metadata`,
      `created_at`) with created-at and target indexes;
    - `reports` (`id`, `nest_id`, `reason`, nullable `details`,
      `reporter_hash`, `status`, `created_at`, `updated_at`) with nest,
      status, and open-source indexes; there is deliberately no foreign key to
      `nests`;
    - `nests_admin_created_idx` for the admin listing order.
  - Configuration adds `[[admin_tokens]]` TOML entries, a single
    `FLOCK_ADMIN_TOKEN` environment override, `FLOCK_REPORT_HASH_SALT`, and
    `FLOCK_RATE_LIMIT_*` values with validated defaults. An explicitly empty
    `FLOCK_ADMIN_TOKEN` disables the admin API. Production requires a report
    hash salt. Tokens must be 32–512 printable ASCII characters without spaces;
    configured sets need at least one full `admin` capability and no duplicate
    token values.
  - `internal/admin` provisioned at startup hashes configured tokens with
    SHA-256, upserts by digest, and revokes active tokens missing from
    configuration. Authentication compares every active digest with
    `crypto/subtle.ConstantTimeCompare` and does not exit early. Principal
    capabilities are `admin` and `read_only`; endpoints require `read` or
    `admin`.
  - `internal/store` adds token sync/list, report create/list/status update,
    admin nest listing, and atomic moderation with audit. Report creation is a
    single conditional insert that rejects unknown/delisted listings and
    duplicate open reports inside the 24-hour window.
  - `internal/admin` adds report validation (`reason` 1–64 lowercase
    snake_case with unknown values accepted, optional `details` ≤2000
    characters), HMAC-SHA256 reporter hashing with the configured salt, admin
    nest/report list pagination with filter-bound 24-hour cursors, delist/relist,
    and report status transitions.
  - `internal/http` adds:
    - `POST /api/v1/nests/{nest_id}/reports` (`201`, `404` for unknown or
      delisted, `429` for the duplicate window, `400` for invalid input);
    - `GET /api/v1/admin/nests`, `PATCH /api/v1/admin/nests/{nest_id}`,
      `GET /api/v1/admin/reports`, and
      `PATCH /api/v1/admin/reports/{report_id}`;
    - bearer authentication with `401 unauthorized` / `403 forbidden`, and
      `Cache-Control: no-store` on every admin response;
    - `features.reports=true` in the well-known document.
  - Delist sets `status='delisted'` immediately and is idempotent. Relist sets
    `status='listed'`, clears `consecutive_failures` and `last_error`, and sets
    `next_check_at=now()` so the existing health worker verifies asynchronously.
    A relist whose URL is now held by another active listing returns
    `409 conflict` and writes no audit row.
  - Every moderation mutation writes exactly one `admin_audit` row in the same
    transaction: `actor` is the admin token ID (`adt_...`), actions are
    `nest.delist`, `nest.relist`, and `report.update`, and metadata carries the
    reason or report status.
  - Admin list orders are `created_at DESC, nest_id ASC` for nests and
    `created_at DESC, id ASC` for reports. Cursors are opaque base64url JSON,
    bound to the status and optional nest filter, and expire after 24 hours.
  - `internal/ratelimit` is a bounded, concurrency-safe fixed-window limiter
    with injectable clock and key-count bound. It is wired per source to
    registration (challenge/register/update/delete), search/detail, report
    creation per source, report creation per source+listing, and admin requests
    before authentication. Over-limit responses use the shared
    `429 rate_limited` envelope, a rounded-up `Retry-After`, and a
    `retry_after` detail.
  - ADR-0006 records token storage, capabilities, audit atomicity, report
    privacy, relist behavior, and the in-memory limit decision. Architecture,
    security, deployment, README, `.env.example`, `flock.example.toml`, and
    compose are updated.
- **What is stubbed or missing:**
  - No report purge job. Reports are retained indefinitely, which the protocol
    permits ("MAY retain reports longer"). The default 180-day closed-report
    retention is not implemented; F08 can add a purge policy.
  - No audit-log endpoint. v1 defines none; audit rows are inspected with SQL.
  - Admin token provisioning is configuration + restart. There is no CLI or API
    to create, rotate, or revoke a token online. Revocation on startup means all
    replicas must share the same token configuration.
  - Rate limits are per process and reset on restart. There is no shared
    PostgreSQL or Redis limiter.
  - Proxy-header trust is not configured. Behind a reverse proxy, `c.IP()` is
    the proxy address, so source limits are effectively global until F08 or
    deployment config adds trusted proxy support.
  - No CAPTCHA or proof-of-work at the edge; the protocol only says a flock
    SHOULD require one when abuse is detected.
  - No report notifications or operator email/Slack integration.
  - `features.reports` is always true; there is no config toggle to disable the
    public report endpoint.
  - Admin pagination is forward-only (`page.prev` is always `null`) and has no
    total counts, matching the shared page envelope.
  - No metrics endpoint; rate-limit and moderation counters are not exported.
  - Federation is not implemented (F07).
- **Traps:**
  - `0006_admin` is applied and immutable. Add a new forward-only migration;
    never edit it. Run `flock migrate` before serving or admin/report queries
    fail on missing tables.
  - Startup token sync revokes every active token that is absent from the
    current configuration. Every replica must use the same token set, or a
    restart of one replica revokes tokens another still serves.
  - `FLOCK_ADMIN_TOKEN` overrides TOML tokens. An empty value disables the admin
    API rather than failing validation. Do not pass an empty variable expecting
    TOML tokens to survive.
  - Tokens are hashed with SHA-256 because they are operator-generated
    high-entropy secrets, not passwords. Do not add a low-entropy human token;
    config enforces 32 characters, but operators must still generate randomly
    (`openssl rand -base64 48`).
  - `report_hash_salt` is required in production; changing it resets duplicate
    detection and makes old reporter hashes unlinkable (which is acceptable for
    privacy but changes abuse behavior).
  - The duplicate-report rule checks open reports created in the last 24 hours
    for the same `(nest_id, reporter_hash)`. An older open report does not block
    a new one, so multiple open reports can exist after the window.
  - `reports` has no foreign key. Deleting a nest leaves its reports and their
    `nest_id`; admin report queries still return them.
  - Reporter hashes are HMAC-SHA256 and never serialized. Do not add them to a
    response or log line.
  - Relist resets failure state and sets `next_check_at=now()`. For a fake or
    offline domain, the next health check can immediately move it to
    `unreachable`; that is expected, not a relist failure.
  - A relist URL conflict is `409 conflict` from the partial unique index. It
    writes no audit row and leaves the record delisted. The protocol does not
    define this case; F06 should not assume a different status code.
  - Audit `actor` is the token ID, not the label or hash. Actions are exact
    strings `nest.delist`, `nest.relist`, and `report.update`. Metadata is JSON
    (`{"listed":false,"reason":"..."}` or `{"status":"resolved"}`).
  - Admin list cursors are filter-bound: changing `status` or the report
    `nest_id` filter returns `400 invalid_cursor`. `limit` is not bound. They
    are opaque but not signed, same as F04 cursors.
  - Admin responses must stay `no-store`, including 401, 403, and 429; the
    middleware sets it before authentication.
  - Rate limiters run before admin authentication on purpose, so failed bearer
    guesses count. Search and registration limits are consumed even by requests
    that later fail validation.
  - `Retry-After` is rounded up to whole seconds. The duplicate-report 429 uses
    the 24-hour protocol window, while a limiter 429 uses its configured
    window.
  - `c.IP()` is the direct peer. Do not trust `X-Forwarded-For` without a
    deliberate proxy configuration; that is a deployment decision, not an
    implicit header parse.
  - `features.reports` is true and the well-known test asserts it. If a future
    toggle is added, the endpoint must return `404 not_found` when false, per
    the protocol.
  - Public report `details` are stored verbatim and returned only in the report
    object; never render them as HTML or put them in logs.
  - `make test-integration` still lists only `internal/store` and
    `internal/health`; admin HTTP coverage is in `go test ./...`. Store tests
    include reports, moderation, and token sync.
  - PostgreSQL 18's official image stores data at
    `/var/lib/postgresql/<major>/docker`; the compose volume mounts
    `/var/lib/postgresql`, not `/var/lib/postgresql/data`.
  - Test schemas set `search_path = <schema>, public` so the database-wide
    `pg_trgm` operator classes resolve. Keep `public` in both
    `internal/store/testdb_test.go` and `internal/health/integration_test.go`.
  - Applied migrations are immutable. `0004_search` creates the trusted
    `pg_trgm` extension in `public`; the migration role needs permission to do
    that, or the operator must pre-create it.
  - Search indexes are partial on `status <> 'delisted'`. Any new public query
    must use the same predicate or it cannot use those indexes. Do not move the
    delisted filter into the handler.
  - `SearchNests` and the admin list methods return up to `limit + 1` rows by
    design. The services trim the page and only emit a cursor when the extra row
    exists.
  - Name cursors use the database-computed `lower(name)` in
    `SearchRow.NameKey`; do not derive it with Go `strings.ToLower`.
  - `last_seen` and `created` keyset predicates are mixed-direction:
    `time < key OR (time = key AND nest_id > key)`, ordered `time DESC,
    nest_id ASC`. Do not simplify to a tuple comparison.
  - Cursors are bound to the endpoint, sort, and exact normalized filter set
    (24-hour TTL). `limit` is intentionally not bound. `cursor=` with an empty
    value is `400 invalid_cursor`, not an absent cursor.
  - `q` is literal text for search, not an FTS expression. Keep
    `plainto_tsquery` plus escaped `ILIKE` (`ESCAPE '!'`, escaping `!`, `%`,
    `_`).
  - The FTS configuration is `simple`, so there is no stemming.
  - The API version filter uses `api_versions @> ARRAY[$1]::text[]` so the GIN
    array index can be used.
  - `SearchNests` feature filters pass JSONB as `[]byte` plus `::jsonb`. Do not
    pass a Go map directly to pgx.
  - Public detail must not reveal whether a hidden record exists: unknown and
    delisted both return `404 not_found`.
  - Status values are `listed`, `unreachable`, `delisted`. Store `GetNest`
    returns every status; only `SearchNests` and `GetPublicNest` exclude
    delisted.
  - Health checks must use `internal/verify`, never raw HTTP.
  - `ClaimDueNests` leases a record by moving `next_check_at` forward before the
    fetch. Do not reset it in health code.
  - `CheckNow` returns `ErrNotFound` for delisted records so it cannot reveal or
    resurrect a hidden listing. Admin relist sets the record to `listed` and
    `next_check_at=now()` instead of calling `CheckNow` synchronously.
  - Never hand-edit `spec/`. Fix `huginn-protocol`, run `make sync-spec`.
  - Canonical signing bytes are exactly
    `huginn-flock-v1\n{action}\n{nest_id}\n{url}\n{challenge}\n{timestamp}`
    with LF separators and no trailing newline.
  - Challenges are SHA-256 hashed at rest. Never log or store plaintext.
  - Never rewrite a signed URL. Reject non-canonical input instead.
  - `internal/verify` dials validated IPs and re-checks redirects. Loopback
    addresses require `FLOCK_ALLOW_LOOPBACK_HTTP=true`, which production
    rejects.
  - Key rotation must happen in place. Do not remove the URL+key change guard
    in `registry.Update`.
  - Delisted rules: register returns `409 conflict`, update returns `404`, owner
    delete returns `409`. The active-URL unique index excludes `delisted`, so a
    new nest may register that URL; admin relist then returns `409` if the URL
    is still held.
  - JSONB values are passed to pgx as `[]byte` (raw JSON) and scanned into
    `[]byte`. Do not pass a Go struct directly to a JSONB parameter.
  - The shared error envelope always includes `details` (`null` when empty).
  - The API JSON limit is 64 KiB even though Fiber's global body limit is 1 MiB.
  - Fiber returns 405 for a known path with the wrong method; the error handler
    maps it to `method_not_allowed`.
  - `Huginn-Spec-Version` is set in middleware before the request ID middleware,
    so it is present on errors as well.
  - Import the HTTP package as `flockhttp` because its package name is `http`.
  - The development seed refuses `FLOCK_ENV=production`; do not weaken that
    guard. Its fake domains fail real health checks once the one-day
    `next_check_at` delay passes.
- **Commands:**
  - `docker compose up -d --build` (PostgreSQL + migrate + flock)
  - `docker compose up -d postgres` (database only)
  - `docker compose exec -T postgres psql -U flock -d flock`
  - `export FLOCK_DATABASE_URL='postgres://flock:flock-dev-only@localhost:5432/flock?sslmode=disable'`
  - `make migrate`, `make dev`, `make check`
  - `make seed` (development demo listings; requires `FLOCK_DATABASE_URL`)
  - `TEST_DATABASE_URL='postgres://flock:flock-dev-only@localhost:5432/flock?sslmode=disable' make test-integration`
  - `TEST_DATABASE_URL='postgres://flock:flock-dev-only@localhost:5432/flock?sslmode=disable' go test -race -count=1 ./...`
  - `node ../protocol/scripts/contract-check.mjs --spec spec`
  - `shasum -a 256 spec/manifest.json` (must match `spec/SPEC_SOURCE`)
  - `curl -fsS localhost:8081/healthz`, `/readyz`,
    `/.well-known/huginn-flock.json`
  - `curl -fsS 'localhost:8081/api/v1/nests?q=gaming&sort=last_seen&limit=10'`
  - `curl -fsS 'localhost:8081/api/v1/nests?tag=community&feature=media&api_version=v1'`
  - `curl -fsS 'localhost:8081/api/v1/nests/nst_01ARZ3NDEKTSV4RRFFQ69G5FAV'`
  - `curl -i 'localhost:8081/api/v1/nests?cursor=bogus'`
  - Report smoke:
    `curl -i -X POST localhost:8081/api/v1/nests/nst_01ARZ3NDEKTSV4RRFFQ69G5FAV/reports -H 'Content-Type: application/json' -d '{"reason":"spam"}'`
  - Admin smoke:
    `curl -i localhost:8081/api/v1/admin/nests -H "Authorization: Bearer $FLOCK_ADMIN_TOKEN"`
  - Delist/relist smoke:
    `curl -i -X PATCH localhost:8081/api/v1/admin/nests/nst_01ARZ3NDEKTSV4RRFFQ69G5FAV -H "Authorization: Bearer $FLOCK_ADMIN_TOKEN" -H 'Content-Type: application/json' -d '{"listed":false,"reason":"test"}'`
  - Audit inspection:
    `psql "$FLOCK_DATABASE_URL" -c 'SELECT * FROM admin_audit ORDER BY created_at DESC LIMIT 10'`
  - Immediate health check:
    `UPDATE nests SET next_check_at = now() WHERE nest_id = 'nst_...';`
- **Open questions / protocol gaps:**
  - Relisting a delisted record whose URL is now held by another active listing
    is undefined by v1. The flock returns `409 conflict` and leaves the record
    delisted. If the protocol later defines conflict resolution, change it
    there first.
  - The protocol sets a default 180-day retention after the last status change
    but permits longer retention. The flock retains indefinitely; a purge
    policy is future hardening.
  - The protocol says a flock SHOULD require proof-of-work or CAPTCHA at the
    edge when report abuse is detected. No edge integration exists; only rate
    limits and the 24-hour duplicate window do.
  - Admin tokens are operator-issued out of band. There is no provisioning
    protocol or endpoint, so rotation requires a configuration change and
    restart.
  - v1 has no audit endpoint, so operators use SQL. Adding one is later
    additive API work.
  - `features.reports` has no config toggle; it is always true.
  - Rate limiting is per process. The protocol does not define distributed
    semantics; multiple replicas each allow the configured rate.
  - Proxy-header trust is not part of the protocol. Deployments behind a
    reverse proxy must decide how to key per-source limits; current behavior
    uses the direct peer address.
  - Admin list ordering is not defined by the protocol. The flock uses
    `created_at DESC, nest_id ASC` for nests and `created_at DESC, id ASC` for
    reports. Clients should not depend on a specific order beyond the shared
    envelope.
  - `page.prev` remains `null`; the protocol does not define backward-walk
    semantics for these list endpoints.
  - No total counts; the shared page schema has no count field.
  - `member_count` is not part of the RC listing, so search cannot rank by it.
  - Health checks still validate identity/schema but do not replace the listing
    snapshot when non-identity metadata drifts.
  - `features.flock_registration = false`: the implementation accepts it only
    when a matching key is present. The protocol does not say a flock must
    refuse registration when false.
  - Atomic URL+key moves are not defined. ADR-0002 forbids changing both in one
    signed action; two updates are required.

## Current state

| Item | State |
|---|---|
| Git repository | initialized; `origin` is `github.com:n45037/huginn-flock` |
| Go module | `github.com/huginn/huginn-flock` |
| Fiber app | working |
| PostgreSQL schema | `0001_init`, `0002_registry`, `0003_health`, `0004_search`, `0005_search_last_seen`, `0006_admin` |
| Protocol snapshot | `1.0.0-rc.1`, manifest verified |
| Registry | signed challenge/register/update/delete working |
| Public search/detail | working: FTS/trigram, filters, keyset cursors |
| Health checker | working: lease claims, workers, transitions, backoff, metrics |
| Reports | working: public filing, 24-hour window, salted reporter hashes |
| Admin | working: hashed tokens, capabilities, audit, delist/relist, report queue |
| Rate limits | working: per-source fixed windows with 429/Retry-After |
| Docker image | working |
| CI | workflow present, not yet run remotely |
| Current chunk file | `plans/05-admin-moderation.md` complete |
| Next chunk file | `plans/06-client-integration.md` not materialized |

## Session log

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
