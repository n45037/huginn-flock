# PROGRESS.md — Huginn Flock

Updated: 2026-12-08 by OpenCode (F04 search)

## Hand-off

- **Last session:** 2026-12-08 — implemented F04 search end to end and verified
  it against PostgreSQL, the development seed data, and live HTTP.
- **Current chunk:** F04 — Search. **Status: complete.** Do not start F05 in
  this session.
- **Next chunk:** F05 — Admin and moderation. `plans/05-admin-moderation.md` is
  **not materialized**; materialize it from the master plan before coding.
  Start with hashed admin-token authentication, the `admin_audit` table,
  delist/relist, and the public report endpoint from
  `spec/docs/flock.md` sections 9 and 10.
- **Build/test:** green.
  - `make check` passes (go vet, golangci-lint v2.15.0 with 0 issues,
    `go test ./...`, build).
  - `TEST_DATABASE_URL=... make test-integration` passes against PostgreSQL 18
    (`internal/store` and `internal/health`).
  - `TEST_DATABASE_URL=... go test -race -count=1 ./...` passes.
  - Contract check passes:
    `node ../protocol/scripts/contract-check.mjs --spec spec` →
    spec `1.0.0-rc.1`, 99 golden, 94 invalid, 93 schemas, manifest verified.
  - Live smoke passed against the seeded development database: default list,
    `q`, tag AND, feature AND, `api_version`, all three sorts, multi-page
    keyset walks with no duplicates, filter-bound cursor rejection with
    `400 invalid_cursor`, SQL-injection strings returning no rows, delisted
    detail returning `404`, and malformed detail IDs returning `400`.
- **What works:**
  - Migration `0004_search` enables `pg_trgm` in `public` and adds:
    - a generated `search_vector` with name weight A and description weight B,
      plus a partial GIN index;
    - partial trigram GIN indexes on `name` and `description`;
    - partial GIN indexes on `features` (`jsonb_path_ops`) and `api_versions`;
    - partial keyset indexes on `(lower(name), nest_id)`,
      `(last_seen_at DESC, nest_id)`, and `(created_at DESC, nest_id)`;
    - a `(tag, nest_id)` index on `nest_tags`.
  - Migration `0005_search_last_seen` backfills `last_seen_at` from `created_at`
    and makes it `NOT NULL`, so the `last_seen` sort and its cursors are total.
  - `internal/store/search.go` adds:
    - `SearchNests` with `q`, ANDed repeated tags, ANDed features, an API
      version filter, three keyset orders, `status <> 'delisted'`, `limit + 1`
      probing, and batched tag hydration;
    - `GetPublicNest`, which returns `ErrNotFound` for unknown and delisted
      records alike;
    - `loadTagsForNests` to avoid per-row tag queries.
  - `internal/search` adds a Fiber-free service with `Params`, `Sort`, `Page`,
    `Search`, and `Get`. Normalization trims and bounds `q`, defaults `limit` to
    50, sorts/de-duplicates repeatable filters, and validates every value
    again. The store receives only typed parameters.
  - Cursors are base64url JSON with protocol version, sort, a SHA-256
    fingerprint of the normalized filter set, a 24-hour expiry, the last row's
    sort key, and its `nest_id`. Changing `q`, tags, features, `api_version`, or
    sort returns `400 invalid_cursor` without touching the store. Changing
    `limit` is allowed. Name cursors carry PostgreSQL's `lower(name)` value from
    the row so non-ASCII casing cannot break a walk.
  - `internal/http` adds `GET /api/v1/nests` and
    `GET /api/v1/nests/{nest_id}`. The list route validates `q` (trimmed,
    1–200 characters), at most 10 unique tags, at most 32 unique features,
    `api_version`, `sort`, `limit` (1–100), and `cursor`; duplicate scalar
    parameters are rejected. Responses use the shared `{items, page}` envelope;
    `prev` is `null` and `items` is `[]` when empty. Detail validates the
    `nst_` ULID, returns `listed` and `unreachable` records, and maps unknown
    and delisted records to the same `404 not_found`.
  - `main` wires the search service into the HTTP server; both routes return
    `503 unavailable` if it is not configured.
  - `scripts/seed-dev.sh` and `make seed` insert four public demo listings and
    one delisted listing with deterministic IDs. The script refuses
    `FLOCK_ENV=production` and sets `next_check_at` one day out so the health
    checker does not hammer the fake domains.
  - ADR-0005 records indexing, keyset pagination, cursor binding, and expiry.
    Architecture, security, deployment, README, and PLAN docs are updated.
  - Tests cover FTS and substring relevance, every filter and AND semantics,
    visibility, all three sort orders, multi-page keyset walks, `limit + 1`
    probing, cursor round-trips/mismatch/expiry/malformed values, SQL injection
    as literal text, empty pages, parameter validation, golden fixtures for the
    list and detail responses, and error mapping.
- **What is stubbed or missing:**
  - No reports, admin authentication, audit log, delist/relist, or per-source
    rate limiting; that is F05. `features.reports` is still `false`; the public
    report route does not exist.
  - No relevance ranking. Protocol v1 fixes the three sort orders, so `q` is a
    filter only. Adding a relevance sort would be a protocol change.
  - Pagination is forward-only: `page.prev` is always `null`. The protocol
    permits null and does not define backward-walk semantics for this endpoint.
  - No total item counts; the shared page schema has no count field.
  - No metrics endpoint; search has no counters yet. F08 owns observability.
  - Federation is not implemented (F07).
  - Health checks still validate identity/schema but do not replace the listing
    snapshot when non-identity metadata drifts. Revisit only if the protocol
    defines drift behavior.
- **Next task:** materialize `plans/05-admin-moderation.md`, then start F05
  task 1. F05 should:
  - add a forward-only `0006_admin` migration for `admin_audit`, `reports`, and
    the admin token/capability storage decision;
  - hash operator-issued admin tokens at rest, compare in constant time, ship
    no default credential, and add `/api/v1/admin` bearer authentication;
  - implement `GET /api/v1/admin/nests`, `PATCH /api/v1/admin/nests/{nest_id}`
    for delist/relist with audit, and the report list/update routes;
  - implement `POST /api/v1/nests/{nest_id}/reports` with bounded `reason` and
    `details`, reporter-address hashing only, 404 for unknown/delisted, and
    `features.reports = true`;
  - use `TriggerNestCheck` or an asynchronous check on relist so the admin
    response is not blocked; set the record back to `listed` before invoking
    relist semantics, and handle the case where a new active listing now holds
    the old URL;
  - add per-source rate limits for registration, updates, reports, admin auth,
    and search, with `429 rate_limited` and `Retry-After`;
  - test unauthorized/forbidden admin calls, token hashing, delisted
    visibility, report retention/404 behavior, relist checks, and rate limits.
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
  - `make test-integration` requires `TEST_DATABASE_URL` and runs
    `internal/store` plus `internal/health` with `-count=1`. Each test creates
    and drops a temporary schema. Search has store integration coverage and
    service/handler unit coverage, but no separate integration target.
  - The compose `migrate` service is one-shot; `docker compose up -d` waits for
    it to complete before starting flock. The flock binary does not auto-migrate.
  - Always run `flock migrate` before `serve`; `0004_search` must be applied or
    every list/detail query fails on the missing `search_vector` column, and
    `0005_search_last_seen` must be applied for the non-null sort key.
  - Applied migrations are immutable. Do not edit `0004_search` or
    `0005_search_last_seen`; add a new forward-only file. `0004` creates the
    trusted `pg_trgm` extension in `public`; the migration role needs permission
    to do that, or the operator must pre-create it in `public`.
  - Test schemas set `search_path = <schema>, public` so the database-wide
    `pg_trgm` operator classes resolve. Keep `public` in both
    `internal/store/testdb_test.go` and `internal/health/integration_test.go`.
  - Search indexes are partial on `status <> 'delisted'`. Any new public query
    must use the same predicate or it cannot use those indexes. Do not move the
    delisted filter into the handler.
  - `SearchNests` returns up to `limit + 1` rows by design. The service trims the
    page and only emits a cursor when the extra row exists. Do not append the
    extra row or paginate again on it.
  - Name cursors use the database-computed `lower(name)` stored in
    `SearchRow.NameKey`; do not derive it with Go `strings.ToLower`, which can
    differ for non-ASCII names.
  - `last_seen` and `created` keyset predicates are mixed-direction:
    `time < key OR (time = key AND nest_id > key)`, ordered `time DESC,
    nest_id ASC`. Do not simplify to a tuple comparison.
  - Cursors are bound to the endpoint, sort, and exact normalized filter set
    (24-hour TTL). `limit` is intentionally not bound. `cursor=` with an empty
    value is `400 invalid_cursor`, not an absent cursor.
  - `q` is literal text for search, not an FTS expression. `plainto_tsquery`
    plus escaped `ILIKE` (`ESCAPE '!'`, escaping `!`, `%`, `_`) is deliberate;
    do not pass user text to `to_tsquery` or `websearch_to_tsquery`.
  - The FTS configuration is `simple`, so there is no stemming. Searching
    `readers` does not match `reading` unless a trigram substring matches.
  - The API version filter uses `api_versions @> ARRAY[$1]::text[]` so the GIN
    array index can be used. `= ANY(api_versions)` is correct SQL but may not
    use the index.
  - `SearchNests` feature filters pass JSONB as `[]byte` plus `::jsonb`, matching
    the existing store convention. Do not pass a Go map directly to pgx.
  - Public detail must not reveal whether a hidden record exists: unknown and
    delisted both return `404 not_found` with the same envelope.
  - Status values are `listed`, `unreachable`, `delisted`. Store `GetNest`
    returns every status for registry/health/admin; only `SearchNests` and
    `GetPublicNest` exclude delisted.
  - Health checks must use `internal/verify`, never raw HTTP. `verify.Verify`
    enforces schema, identity, SSRF policy, redirects, deadlines, and body caps.
  - `health_check_workers` is bounded 1–64 and `health_failure_threshold` 1–10.
    The protocol default threshold of 3 is part of v1 behavior.
  - `ClaimDueNests` leases a record by moving `next_check_at` forward before the
    fetch. Do not reset it in health code; success/failure recording sets the
    real next interval.
  - Tests that use a frozen clock must force `next_check_at` explicitly after
    inserting a row: the migration default is database `now()`, which is later
    than a test clock captured before the insert.
  - `CheckNow` returns `ErrNotFound` for delisted records so it cannot reveal or
    resurrect a hidden listing. F05 must set the record to `listed` before
    invoking relist semantics.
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
    new nest may register that URL. F05 relisting must handle the case where the
    delisted record's URL is now held by another active listing.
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
  - The development seed refuses `FLOCK_ENV=production`; do not weaken that
    guard. Its fake domains will fail real health checks once the one-day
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
  - Manual immediate health check before F05:
    `UPDATE nests SET next_check_at = now() WHERE nest_id = 'nst_...';`
- **Open questions / protocol gaps:**
  - F05 must choose between `TriggerNestCheck` (schedule for the next poll) and
    `CheckNow` (synchronous check before responding). The protocol says relisting
    “schedules a health check”; prefer the trigger or an async check so the
    admin response is not blocked by a 5-second fetch.
  - The protocol fixes the public sort values and their exact order, so there is
    no v1 relevance sort. F04 treats `q` as a filter. Adding relevance ordering
    requires a protocol change; do not add it flock-side.
  - `page.prev` is `null` because the protocol does not define backward-walk
    semantics for the flock list endpoint. Confirm before adding a `prev` walk.
  - The shared page schema has no total count; F04 does not invent one. Any
    count would be an additive protocol field first.
  - `pg_trgm` must be installable in `public` or pre-created there. A deployment
    that forbids extension creation will fail `0004_search`; document the
    precondition at deploy time.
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
  - `member_count` is not part of the RC listing, so search cannot rank by it.
  - No per-source rate limiting yet; F05 owns it. The current 429 only covers
    too many live challenges per nest.

## Current state

| Item | State |
|---|---|
| Git repository | initialized; `origin` is `github.com:n45037/huginn-flock` |
| Go module | `github.com/huginn/huginn-flock` |
| Fiber app | working |
| PostgreSQL schema | `0001_init`, `0002_registry`, `0003_health`, `0004_search`, `0005_search_last_seen` |
| Protocol snapshot | `1.0.0-rc.1`, manifest verified |
| Registry | signed challenge/register/update/delete working |
| Public search/detail | working: FTS/trigram, filters, keyset cursors |
| Health checker | working: lease claims, workers, transitions, backoff, metrics |
| Reports/admin | not implemented (F05) |
| Docker image | working |
| CI | workflow present, not yet run remotely |
| Current chunk file | `plans/04-search.md` complete |
| Next chunk file | `plans/05-admin-moderation.md` not materialized |

## Session log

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
