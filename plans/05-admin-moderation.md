# F05 — Admin and moderation

Status: in progress
Goal: make the directory safe to operate. Add operator-issued admin bearer
tokens with hashed storage and constant-time comparison, an internal audit
trail, delist/relist with an immediate public effect, abuse reports from the
public API, the admin report queue, and per-source rate limits with the
protocol `429 rate_limited` response. Advertise `features.reports = true` once
the public endpoint is live.
Prerequisites: F04 complete. `make check` green. PostgreSQL 18 reachable.
Read first: `AGENTS.md`, `docs/PLAN.md`, `docs/PROGRESS.md`,
`spec/docs/flock.md` sections 9, 10, and 12,
`spec/schemas/flock/report.yaml`, `report-create-request.yaml`,
`report-update-request.yaml`, `report-list-response.yaml`,
`admin-listing-update-request.yaml`, `spec/schemas/common/page.yaml`,
`spec/openapi/flock.v1.yaml` report and admin paths, `docs/architecture.md`,
`docs/security.md`, this file.

## Tasks (5 max)

- [x] **Task 1 — Admin schema, token provisioning, and authentication.**
  Add a forward-only `0006_admin` migration for `admin_tokens`, `admin_audit`,
  `reports`, and the admin listing index. Add store methods to sync configured
  tokens (SHA-256 hashes only), list active tokens, and write audit rows inside
  moderation transactions. Add `internal/admin` token authentication: hash the
  presented bearer, compare every active hash in constant time, resolve the
  token ID and capabilities, and return typed `ErrUnauthorized` / `ErrForbidden`.
  Add TOML `[[admin_tokens]]` entries plus a single `FLOCK_ADMIN_TOKEN`
  environment token, validate token length and capabilities, and ship no
  default. Sync configured tokens at startup and revoke tokens removed from
  configuration. Tests cover hashing, idempotent sync, revocation, constant-time
  comparison behavior, and capability checks.

- [x] **Task 2 — Reports: store, service, and public endpoint.**
  Add store methods `CreateReport` (atomic visibility check, 24-hour open-report
  window per reporter and listing, `rpt_` ULIDs), `ListReports`,
  `UpdateReportStatus`, and report scanning. Add `internal/admin` report
  methods with input normalization and typed errors. Add
  `POST /api/v1/nests/{nest_id}/reports` per `spec/docs/flock.md` section 9:
  validate `reason` (1–64 lowercase snake_case, unknown values accepted) and
  `details` (optional, at most 2000 characters), hash the source address with
  HMAC-SHA256 and a configured salt, return `201` with the `FlockReport`,
  `404 not_found` for unknown or delisted listings, and never return or log
  the reporter hash or raw address. Set `features.reports = true`. Tests cover
  validation, golden fixtures, delisted/unknown listings, duplicate-window
  rejection, and address hashing.

- [x] **Task 3 — Admin HTTP API and moderation flow.**
  Add bearer authentication middleware with `no-store` on every admin response,
  `401 unauthorized` for a missing/invalid token, and `403 forbidden` for a
  valid token without the required capability. Add
  `GET /api/v1/admin/nests` (status filter, keyset pagination),
  `PATCH /api/v1/admin/nests/{nest_id}` for idempotent delist/relist, and
  `GET /api/v1/admin/reports` plus `PATCH /api/v1/admin/reports/{report_id}`.
  Record one audit row per mutation in the same transaction as the change.
  Delist is immediate; relist resets the failure state, sets `listed`, schedules
  `next_check_at = now()`, and does not block on a network fetch. A relist whose
  URL is now held by another active listing returns `409 conflict` (record the
  protocol gap). Wire `internal/admin` into `main`. Tests cover auth
  failures, forbidden read-only tokens, audit rows, delisted visibility,
  relist scheduling, report status transitions, cursor binding, and error
  mapping.

- [x] **Task 4 — Per-source rate limits and abuse controls.**
  Add a concurrency-safe, in-memory fixed-window limiter with injectable clock
  and bounded bookkeeping. Apply limits per source to registration
  (challenge/register/update/delete), search and detail, admin authentication,
  report creation per source, and report creation per source and listing.
  Return `429 rate_limited` with `Retry-After` and a `retry_after` detail.
  Add configuration for each limit with validated defaults and wire the limiter
  groups in `main`. Tests cover window expiry, independent keys, `Retry-After`
  rounding, bounded map cleanup, and the HTTP 429 envelope.

- [ ] **Task 5 — Documentation, verification, and hand-off.**
  Write ADR-0006 for admin token storage, capability checks, audit, and report
  privacy. Update `docs/architecture.md`, `docs/security.md`,
  `docs/deployment.md`, `README.md`, `.env.example`, and `docs/PLAN.md`.
  Run `make check`, the PostgreSQL integration suite, `go test -race ./...`,
  and the protocol contract check. Smoke the report flow, admin auth,
  delist/relist, and rate limiting against PostgreSQL. Review the diff, update
  this file and `docs/PROGRESS.md` with a complete hand-off, and commit each
  task with a conventional message.

## Design notes

- **Token storage.** `admin_tokens` stores only a SHA-256 digest of each token,
  a label, capabilities, and revocation time. Plaintext tokens exist only in
  operator configuration (environment or a secret TOML file). Startup hashes the
  configured tokens, upserts them by digest, and revokes active tokens that
  disappeared from configuration. An empty token list disables the admin API;
  there is no default credential.
- **Constant-time comparison.** The presented token is hashed once and compared
  against all active digests with `crypto/subtle.ConstantTimeCompare`. The loop
  does not exit early on a match. Token digests are fixed 32-byte values, so the
  comparison never depends on token length.
- **Capabilities.** Full `admin` tokens can read and mutate. Optional
  `read_only` tokens can only call the two admin list endpoints. Every endpoint
  declares its own requirement so the `403 forbidden` path is real and tested.
- **Audit.** `admin_audit` is internal; v1 exposes no audit endpoint. Each
  mutation writes an entry with the token ID (never the token or digest),
  action, target, reason/status metadata, and time in the same transaction as
  the change.
- **Reports.** `reports` has no foreign key to `nests` so moderation history
  survives owner deletion, matching the protocol. `details` is untrusted text,
  stored verbatim, never rendered or returned outside the report response.
  `reporter_hash` is HMAC-SHA256 of the source address with a configured salt;
  the raw address and hash never appear in responses or logs. The protocol's
  one-open-report-per-source-and-listing-per-24-hours rule is enforced with a
  query window; older open reports do not block a new report forever.
- **Delist/relist.** Both are idempotent and update `updated_at`. Delist sets
  `status = 'delisted'`, which immediately excludes the record from public SQL.
  Relist sets `status = 'listed'`, clears `consecutive_failures` and
  `last_error`, and sets `next_check_at = now()` so the existing health worker
  verifies it asynchronously. The admin response is never blocked by a fetch.
  Relisting a URL that a different active listing now owns cannot satisfy the
  partial unique index; return `409 conflict` and audit nothing.
- **Pagination.** The protocol fixes no admin sort. Use `created_at DESC,
  nest_id ASC` for listings and `created_at DESC, id ASC` for reports, with
  opaque, filter-bound, 24-hour cursors matching the F04 cursor style. Both
  lists use the shared `{items, page}` envelope and `prev: null`.
- **Rate limits.** Limits are in-memory per process because PostgreSQL remains
  the only durable store. A fixed window is sufficient for abuse control and
  keeps the code small. Keys are the source address from Fiber plus a bucket
  name; report creation uses both a per-source bucket and a per-source+
  listing bucket. The registry's existing active-challenge cap stays.
- **Retention.** Reports are retained indefinitely for now, which the protocol
  permits ("MAY retain reports longer"). Delisting or deleting a listing never
  removes reports. A purge policy can arrive in F08.

## Acceptance criteria

- `0006_admin` applies cleanly on an existing F04 database and on a fresh
  database.
- No admin token is stored in plaintext, and no default token exists. A
  configured token works; a removed or revoked token returns `401`.
- A valid read-only token gets `200` from admin lists and `403` from mutations;
  a missing or invalid bearer gets `401`.
- Delist hides the record from public list and detail immediately and is
  idempotent; relist restores it, clears failure state, schedules a check, and
  is idempotent.
- Every admin mutation writes exactly one audit row with the token ID, action,
  target, reason/status, and time; audit failure rolls back the mutation.
- Public report creation returns the golden `FlockReport` shape, rejects bad
  reasons/details, returns `404` for unknown and delisted listings, enforces
  the 24-hour window, and never reveals the reporter.
- `features.reports` is `true`; the well-known document matches its schema.
- Rate limits return `429` with `Retry-After` and the standard error envelope,
  and independently keyed sources do not affect each other.
- `make check`, `go test -race ./...`, the PostgreSQL integration suite, and
  the protocol contract check pass.
- `docs/PROGRESS.md` contains a complete hand-off; every source file has the
  AGPL header.

## Verification

- `make check`
- `TEST_DATABASE_URL='postgres://flock:flock-dev-only@localhost:5432/flock?sslmode=disable' make test-integration`
- `TEST_DATABASE_URL='postgres://flock:flock-dev-only@localhost:5432/flock?sslmode=disable' go test -race -count=1 ./...`
- `node ../protocol/scripts/contract-check.mjs --spec spec`
- `curl -i -X POST localhost:8081/api/v1/nests/nst_01ARZ3NDEKTSV4RRFFQ69G5FAV/reports -H 'Content-Type: application/json' -d '{"reason":"spam"}'`
- `curl -i localhost:8081/api/v1/admin/nests`
- `curl -i localhost:8081/api/v1/admin/nests -H 'Authorization: Bearer <token>'`
- `curl -i -X PATCH localhost:8081/api/v1/admin/nests/nst_01ARZ3NDEKTSV4RRFFQ69G5FAV -H 'Authorization: Bearer <token>' -H 'Content-Type: application/json' -d '{"listed":false,"reason":"test"}'`
- `curl -i 'localhost:8081/api/v1/nests?limit=1'` repeatedly until `429`
- `git diff --check`

## Stop rule

Do not start F06. Update `docs/PROGRESS.md` with a complete hand-off and stop.
