# PROGRESS.md — Huginn Flock

Updated: 2026-12-08 by OpenCode (F02 registry)

## Hand-off

- **Last session:** 2026-12-08 — implemented F02 registry end to end and
  vendored the `huginn-protocol` `1.0.0-rc.1` snapshot.
- **Current chunk:** F02 — Registry. **Status: complete.** Do not start F03 in
  this session.
- **Next chunk:** F03 — Health checker. `plans/03-health.md` is **not
  materialized**; materialize it from the master plan before coding.
- **Build/test:** green.
  - `make check` passes (go vet, golangci-lint v2.15.0 with 0 issues,
    `go test ./...`, build).
  - `TEST_DATABASE_URL=... make test-integration` passes against PostgreSQL 18.
  - Contract check passes:
    `node ../protocol/scripts/contract-check.mjs --spec spec` →
    spec `1.0.0-rc.1`, 99 golden, 94 invalid, 93 schemas, manifest verified.
  - A one-off end-to-end smoke test passed against PostgreSQL and a local HTTP
    nest: register `201`, replay `401 challenge_expired`, duplicate `409
    conflict`, tampered signature `401 invalid_signature`, update `200`,
    delete `204`, idempotent delete `204`, re-register `201`. The temporary
    script is not committed.
- **What works:**
  - `spec/` is the entire RC snapshot: contracts, docs, `CHANGELOG.md`,
    `LICENSE`, `manifest.json`, `SPEC_VERSION`, and `SPEC_SOURCE`.
    `make sync-spec` now vendors the whole snapshot and records the source tag,
    commit, content commit, and manifest SHA-256. A Go test verifies
    `SPEC_VERSION` and the manifest hash.
  - `/.well-known/huginn-flock.json` uses the RC shape: `spec_version`, `flock`
    (name, nullable description, `public_url`, software), `api` (versions and
    base URL), `features` (`reports: false`, `federation: false`), and `limits`
    (`max_tags`, `health_check_interval_ms`, `report_max_length`).
  - Every response carries `Huginn-Spec-Version`; every non-2xx JSON response
    uses `{error:{code,message,details,request_id}}` with stable protocol codes.
  - Config adds `description`, `public_url`, `health_check_interval`, and the
    development-only `allow_loopback_http`. Production rejects a non-HTTPS
    public URL and loopback HTTP.
  - `internal/nesturl` enforces canonical URLs: HTTPS (loopback HTTP only when
    enabled), lowercase scheme/host, no default port, userinfo, query,
    fragment, dot segments, trailing slash, or non-ASCII host; 2048-byte cap.
  - `internal/verify` fetches `{url}/.well-known/huginn` through the SSRF-safe
    client: validated DNS/IP dial, denied special-purpose ranges and
    IPv4-mapped IPv6, two-redirect cap with re-validation, 5-second total
    deadline, 64 KiB body cap, JSON content type, TLS 1.2+, no proxy/cookies,
    full document schema checks.
  - `internal/id` generates and validates Crockford ULIDs with type prefixes.
  - Migration `0002_registry` reshapes `nests` and `registration_challenges` to
    the RC model. Store methods cover challenge issue/lookup/consume/count and
    listing create/get/update/delete with nested tags, active-URL uniqueness,
    delisted rules, and JSONB feature/limit/software snapshots.
  - `internal/registry` issues 43-character base64url challenges (32 random
    bytes, 300 seconds, single-use, SHA-256 hashed at rest, bound to action,
    nest ID, and canonical URL, max 10 live per nest). It verifies the exact
    canonical bytes and Ed25519 signature before consuming the challenge,
    enforces the 300-second timestamp window, and implements register, update,
    and delete.
  - Register creates a `listed` snapshot with `verified_at`/`last_seen_at`;
    update replaces the snapshot and leaves the previous listing unchanged on
    verification failure; delete is idempotent after signature verification and
    returns `409` for a delisted record.
  - Update key rotation happens in place. A URL change requires the current
    listing key; changing URL and key in one action is rejected so a hostile
    well-known document cannot hijack a listing. See ADR-0002.
  - HTTP routes: `POST /api/v1/challenges`, `POST /api/v1/nests`,
    `PUT /api/v1/nests/{nest_id}`, `DELETE /api/v1/nests/{nest_id}` with JSON
    content-type and 64 KiB body enforcement. Handler tests cover error mapping,
    rate-limit headers, method-not-allowed, and a golden listing fixture.
  - ADR-0002 (signed registration) and ADR-0003 (SSRF client) are written.
- **What is stubbed or missing:**
  - No public `GET /api/v1/nests` list/detail yet; that is F04. A registered
    listing can only be inspected through the database right now.
  - No health checker (F03). `features.reports` is `false` until F05; reports,
    admin moderation, audit, and per-source rate limiting are not implemented.
  - Challenge issuance is only bounded per nest (10 live). There is no
    per-source/per-URL rate limit yet; the 429 path exists for the bound.
  - No federation; `features.federation` is false.
  - No git remote is configured; commits are local only.
  - `features.flock_registration = false` is not given explicit registration
    semantics by the protocol. The flock accepts a registration only if the
    document carries the signed public key, so a false flag with a missing key
    fails verification; a false flag with a key is currently accepted. Recorded
    as an open question.
- **Next task:** materialize `plans/03-health.md`, then start F03 task 1.
  F03 should:
  - add a worker pool/ticker using `internal/verify` (never raw HTTP) with the
    configured `health_check_interval`;
  - add store queries for due listings and record success/failure, using
    `verified_at`, `last_seen_at`, `consecutive_failures`, and `last_error`;
  - move `listed` to `unreachable` after three consecutive failures and move
    `unreachable` back to `listed` after one success;
  - never change `delisted`;
  - add an admin/ops trigger for an immediate re-check (admin auth lands in F05,
    so keep the trigger internal or defer it);
  - advertise the actual interval in the well-known `limits`.
- **Traps:**
  - PostgreSQL 18's official image stores data at `/var/lib/postgresql/<major>/docker`;
    the compose volume mounts `/var/lib/postgresql`, not `/var/lib/postgresql/data`.
  - `.gitignore` ignores `.env.*` but explicitly un-ignores `.env.example`.
    Never commit a real `.env` or `flock.toml`.
  - `golangci-lint` is v2; config lives in `.golangci.yml`. Run `make tools` if
    it is missing.
  - `make check` runs the PostgreSQL tests only when `TEST_DATABASE_URL` is set;
    otherwise the store integration tests skip. CI sets it.
  - The compose `migrate` service is one-shot; `docker compose up -d` waits for
    it to complete before starting flock. The flock binary does not auto-migrate.
  - Always run `flock migrate` before `serve`.
  - Every outbound fetch must use `internal/verify`, never raw `http.Get`.
  - Verify signatures before consuming challenges and before any write.
  - Store only public nest metadata.
  - Import the HTTP package as `flockhttp` because its package name is `http`.
  - Never hand-edit `spec/`. Fix `huginn-protocol`, run `make sync-spec`.
    `internal/protocol/version_test.go` fails if `SPEC_VERSION` or the
    `manifest.json` SHA-256 in `spec/SPEC_SOURCE` drifts.
  - `make sync-spec` vendors the entire snapshot and refuses a protocol
    contract tree with uncommitted changes. It rewrites `spec/README.md` and
    `spec/SPEC_SOURCE`.
  - The RC well-known path is `/.well-known/huginn-flock.json`; the nest path
    is `/.well-known/huginn` (not `huginn-nest.json`).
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
  - Delete requires the signed `public_key` to equal the stored listing key.
  - Delisted rules: register returns `409 conflict`, update returns `404`, owner
    delete returns `409`. The active-URL unique index excludes `delisted`, so a
    new nest may register that URL. F05 relisting must handle the case where
    the delisted record's URL is now held by another active listing (the unique
    index will reject it).
  - Public search/detail queries must filter `status <> 'delisted'`; store
    `GetNest` returns every status for registry and admin use.
  - Status values are `listed`, `unreachable`, `delisted`. Migration `0002`
    mapped the old F01 statuses.
  - `0002_registry` drops the unused `member_count` and the old `features`
    text array. F01 had no write endpoints; back up before migrating anyway.
  - JSONB values are passed to pgx as `[]byte` (raw JSON) and scanned into
    `[]byte`. Do not pass a Go struct directly to a JSONB parameter.
  - The shared error envelope always includes `details` (`null` when empty).
    Do not add a second error shape.
  - The API JSON limit is 64 KiB even though Fiber's global body limit is 1 MiB.
  - Fiber returns 405 for a known path with the wrong method; the error handler
    maps it to `method_not_allowed`.
  - `Huginn-Spec-Version` is set in middleware before the request ID middleware,
    so it is present on errors as well.
- **Commands:**
  - `docker compose up -d --build` (PostgreSQL + migrate + flock)
  - `docker compose up -d postgres` (database only)
  - `docker compose exec -T postgres psql -U flock -d flock`
  - `export FLOCK_DATABASE_URL='postgres://flock:flock-dev-only@localhost:5432/flock?sslmode=disable'`
  - `make migrate`, `make dev`, `make check`
  - `TEST_DATABASE_URL='postgres://flock:flock-dev-only@localhost:5432/flock?sslmode=disable' make test-integration`
  - `node ../protocol/scripts/contract-check.mjs --spec spec`
  - `shasum -a 256 spec/manifest.json` (must match `spec/SPEC_SOURCE`)
  - `curl -fsS localhost:8081/healthz`, `/readyz`, `/.well-known/huginn-flock.json`
- **Open questions / protocol gaps:**
  - `features.flock_registration = false`: the protocol requires `public_key`
    when true but does not say a flock must refuse registration when false. The
    implementation accepts it only when a matching key is present. Confirm or
    record a decision in a later chunk.
  - Atomic URL+key moves are not defined. ADR-0002 forbids changing both in one
    signed action; two updates are required. Revisit only if the protocol adds
    an explicit rule.
  - `health_check_interval_ms` is advertised but no checker runs yet (F03).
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
| PostgreSQL schema | `0001_init`, `0002_registry` |
| Protocol snapshot | `1.0.0-rc.1`, manifest verified |
| Registry | signed challenge/register/update/delete working |
| Public search/detail | not implemented (F04) |
| Health checker | not implemented (F03) |
| Reports/admin | not implemented (F05) |
| Docker image | working |
| CI | workflow present, not yet run remotely |
| Current chunk file | `plans/02-registry.md` complete |
| Next chunk file | `plans/03-health.md` not materialized |

## Session log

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
