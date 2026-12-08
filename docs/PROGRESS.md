# PROGRESS.md — Huginn Flock

Updated: 2026-12-08 by OpenCode (F07 federation blocker)

## Hand-off

- **Last session:** 2026-12-08 — completed F06 client integration, then
  attempted to start F07 federation. F07 is **blocked**: the vendored protocol
  `1.0.0-rc.1` explicitly excludes federation and requires
  `features.federation` to be `false`. No F07 code was written.
- **Current chunk:** F07 — Federation. **Status: blocked on `huginn-protocol`.**
  `plans/07-federation.md` records the blocker and the required protocol work.
  Do not start F08 in this session.
- **Exact next task:** decide whether to (a) open a `huginn-protocol` chunk to
  define federation, or (b) explicitly defer F07 as post-v1 and then start F08
  hardening/release. Do not invent peer/attribution/freshness fields or flip
  `features.federation` before the protocol changes.
- **Build/test:** green; unchanged by the F07 investigation (no code changes).
  - `make check` passes (go vet, golangci-lint v2.15.0 with 0 issues,
    `go test ./...`, build).
  - `TEST_DATABASE_URL=... make test-integration` passes against PostgreSQL 18
    (`internal/store`, `internal/health`, and `internal/e2e`).
  - `TEST_DATABASE_URL=... go test -race -count=1 ./...` passes.
  - Contract check passes:
    `node ../protocol/scripts/contract-check.mjs --spec spec` →
    spec `1.0.0-rc.1`, 99 golden, 94 invalid, 93 schemas, manifest verified.
  - Live smoke on a migrated and seeded development database (port 18081):
    `/healthz` and `/readyz` return `200` with `Cache-Control: no-store`; the
    well-known document returns `200` with `public, max-age=300`; filtered
    search returns the seeded Alpha Gaming listing with `page.next: null`;
    detail returns the same listing; the seeded delisted ID returns
    `404 not_found` with the shared envelope. All responses carried
    `Huginn-Spec-Version: 1.0.0-rc.1` and `X-Request-Id`.
- **What works:**
  - `docs/client-api.md` is the client integration entry point. It links the
    pinned OpenAPI, flock behavior, conventions, errors, and schemas; documents
    the well-known flow, `/healthz` vs `/readyz`, every search filter and cursor
    rule, detail semantics, response headers, error/retry rules, and the trust
    rule that a client must verify a nest directly at `{url}/.well-known/huginn`.
    It also records that CORS is intentionally absent and browser tooling needs
    a same-origin proxy.
  - `docs/compatibility.md` records the vendored `1.0.0-rc.1` snapshot, flock
    API v1, the nest well-known fields the flock validates, the nest versions
    it accepts and echoes, client compatibility rules, a consumer matrix, and
    the upgrade rules. It explicitly notes the stale adoption tables in the
    immutable `spec/` snapshot.
  - The public discovery surface is unauthenticated and sets no cookies.
    `/.well-known/huginn-flock.json` remains `public, max-age=300`;
    `/healthz` and `/readyz` are now `no-store`. `TestPublicDiscoverySurface`
    locks the headers and the absence of `Access-Control-Allow-Origin`.
  - `internal/e2e` drives the real Fiber app, real store, real registry, real
    search service, and real SSRF-safe verifier against a disposable PostgreSQL
    schema and a fake loopback nest. It requests a challenge, signs the exact
    canonical bytes with Ed25519, registers, searches by
    text/tag/feature/API version, fetches detail, checks an unknown ID and a
    delisted record both return `404 not_found`, and confirms the delisted
    record is absent from search.
  - `make test-integration` includes `./internal/e2e`; the README layout and
    commands mention the package.
  - `docs/architecture.md`, `docs/PLAN.md`, and `README.md` describe the client
    surface, the no-CORS decision, the e2e test, and the F06 completion state.
  - No wire behavior changed: no endpoint, field, header, status, or schema was
    added or modified. `spec/` is untouched.
- **F07 blocker:** the protocol snapshot says v1 flocks are independent
  directories and `features.federation` is `false`; it defines no peer record,
  signed federation payload, public attribution/freshness field, or conflict
  rules. The flock cannot implement F07 without a protocol change. The required
  protocol work is enumerated in `plans/07-federation.md`:
  advertisement/versioning, peer identity and signatures, attribution and
  freshness, direct-registration conflict rules, and admin/safety controls.
  Do not add a hidden ingestion path while advertising federation as false.
- **What is stubbed or missing:**
  - No `huginn-client` implementation; C07 discovery/invites is a later client
    chunk. F06 proves the flock contract and server flow, not the UI.
  - The OpenAPI document is published in the repository (`spec/openapi/`) and
    linked from the client guide. The flock does not serve a runtime
    `/openapi` endpoint because the snapshot uses relative `$ref`s; adding one
    would be a protocol/product decision.
  - CORS is deliberately not implemented. There is no browser client and no
    protocol-defined origin policy. Browser tooling needs a same-origin proxy.
  - The e2e test covers register → search → detail plus unknown and delisted
    visibility. Update, delete, health transitions, reports, and admin flows
    have their own unit/integration coverage but are not repeated in the client
    e2e test.
  - No generated Go/Rust client types are vendored; codegen remains optional
    per the protocol.
  - The vendored `spec/docs/adoption.md` and `spec/docs/compatibility.md` still
    describe the flock as a placeholder. They are immutable at `rc.1`; refresh
    them in `huginn-protocol`, not here.
  - Federation (F07) is blocked on the protocol, not on flock code. Hardening
    and release (F08) remains not started.
- **Traps:**
  - **Do not implement F07 in this repository before the protocol.** v1 says
    `features.federation` must be `false` and federation is out of scope. Any
    peer table, ingestion loop, attribution field, or admin endpoint added now
    would be invented wire behavior.
  - Do not flip `features.federation` to `true` in the well-known document to
    "prepare" for federation; the protocol test and clients expect `false`.
  - `internal/e2e` skips when `TEST_DATABASE_URL` is unset. `make check` is still
    green without PostgreSQL, but it does not prove the e2e flow; run
    `make test-integration` for that.
  - The fake nest serves `/.well-known/huginn` (no `.json`) because that is the
    path the SSRF-safe verifier fetches. Do not change it to the flock
    well-known path.
  - The e2e test must keep using `internal/verify` with loopback enabled; do
    not bypass the SSRF client with a fake verifier, or the test stops covering
    the production fetch path.
  - The e2e test delists with direct SQL because the public API has no delist
    operation. Do not add a test-only endpoint.
  - `TestPublicDiscoverySurface` asserts no `Access-Control-Allow-Origin`. If a
    future browser client needs CORS, change the policy deliberately and update
    this test; do not add a wildcard.
  - `/healthz` and `/readyz` are `no-store`; the well-known document is
    `public, max-age=300`. Keep that split.
  - The OpenAPI document is not served at runtime. If a client asks for a
    runtime contract URL, treat it as a protocol change and record the gap.
  - Do not edit the adoption tables inside `spec/`. The protocol repository owns
    them; the flock's `docs/compatibility.md` records the actual state.
  - `internal/e2e` contains only test files. Do not put production helpers
    there; use the owning package instead.
  - The protocol header is emitted as `X-Request-Id` by Fiber; HTTP header
    names are case-insensitive. Do not add a second request ID header.
  - The live smoke needs `make migrate` and `make seed` (or an equivalent
    populated database) before search/detail have data.
  - `make test-integration` now includes e2e, so it requires PostgreSQL and
    enough time to compile the extra package.
- **Commands:**
  - `docker compose up -d --build` (PostgreSQL + migrate + flock)
  - `docker compose up -d postgres` (database only)
  - `export FLOCK_DATABASE_URL='postgres://flock:flock-dev-only@localhost:5432/flock?sslmode=disable'`
  - `make migrate`, `make seed`, `make dev`, `make check`
  - `TEST_DATABASE_URL='postgres://flock:flock-dev-only@localhost:5432/flock?sslmode=disable' make test-integration`
  - `TEST_DATABASE_URL='postgres://flock:flock-dev-only@localhost:5432/flock?sslmode=disable' go test -race -count=1 ./...`
  - `TEST_DATABASE_URL='postgres://flock:flock-dev-only@localhost:5432/flock?sslmode=disable' go test -count=1 -v ./internal/e2e`
  - `node ../protocol/scripts/contract-check.mjs --spec spec`
  - Live smoke: `FLOCK_PORT=18081 FLOCK_PUBLIC_URL=http://localhost:18081 ./bin/flock serve`
  - `curl -fsS localhost:8081/.well-known/huginn-flock.json`
  - `curl -fsS 'localhost:8081/api/v1/nests?q=gaming&tag=community&feature=media&api_version=v1&sort=last_seen&limit=10'`
  - `curl -fsS 'localhost:8081/api/v1/nests/nst_01ARZ3NDEKTSV4RRFFQ69G5FAV'`
  - `curl -i localhost:8081/healthz`, `curl -i localhost:8081/readyz`
- **Open questions / protocol gaps:**
  - The protocol snapshot's adoption/compatibility tables are stale (written
    before F02). `huginn-protocol` must refresh them; the flock cannot edit the
    snapshot.
  - v1 has no runtime OpenAPI discovery endpoint. The client guide points at
    the repository snapshot. If runtime discovery is required, define it in the
    protocol first.
  - v1 defines no CORS behavior. The native client does not need it; browser
    tooling needs a same-origin proxy.
  - The compatibility matrix describes the contract; `huginn-client` C07 is not
    implemented yet, so its row says the contract is ready, not that discovery
    UI exists.
  - Invite formats are nest/client concerns, not flock API. The flock only
    returns a canonical nest URL plus public metadata.
  - The client must still verify a nest directly. A flock cannot prove ongoing
    identity beyond its health checks and stored snapshot.
  - Federation is the blocking protocol gap. v1 explicitly says it is out of
    scope and requires `features.federation: false`. A future protocol chunk
    must define advertisement/versioning, peer identity and signatures,
    attribution/freshness, direct-registration conflict rules, and admin/safety
    controls before F07 can be coded. See `plans/07-federation.md`.
  - Open product decision: defer F07 as post-v1 and release the v1 scope
    (F01–F06 + F08), or pause the flock and open a `huginn-protocol` federation
    chunk first. The flock must not decide this by inventing a wire surface.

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
| Client integration | working: client guide, no-CORS policy, e2e client flow, compatibility matrix |
| Federation | blocked on `huginn-protocol`; no F07 code |
| Docker image | working |
| CI | workflow present, not yet run remotely |
| Current chunk file | `plans/06-client-integration.md` complete |
| Next chunk file | `plans/07-federation.md` created, blocked |

## Session log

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
