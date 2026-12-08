# Architecture — Huginn Flock

The flock is a replaceable public discovery service for self-hosted Huginn
nests. It stores public nest metadata only. It is never in the message, media,
or account path, and clients can always connect to a nest directly.

## System shape

```text
client / nest
     |
     v
 reverse proxy (TLS)
     |
     v
 flock binary (Fiber)
   |-- middleware: request ID, spec header, logging, recover, rate limits (later)
   |-- handlers: meta, registry (F02), public search/detail (F04), reports/admin (F05)
   |-- registry: challenge + Ed25519 ownership proof (F02)
   |-- verify: SSRF-safe well-known client (F02)
   |-- health: scheduled worker pool, transitions, metrics (F03)
   |-- search: filters, keyset pages, opaque cursors (F04)
     |
     v
 PostgreSQL 18
```

## Packages

| Path | Responsibility |
|---|---|
| `cmd/flock` | CLI: `serve`, `migrate`, `version`; process lifecycle |
| `internal/config` | TOML + `FLOCK_*` environment configuration, validation |
| `internal/http` | Fiber app, routes, middleware, handlers, error envelope |
| `internal/id` | ULID generation and validation for flock-owned IDs |
| `internal/logging` | `log/slog` construction |
| `internal/metrics` | Prometheus registry, request/health collectors, private handler |
| `internal/nesturl` | Canonical nest URL validation; never rewrites input |
| `internal/protocol` | Pinned protocol version constants |
| `internal/registry` | Challenges, canonical bytes, signed register/update/delete |
| `internal/store` | pgx pool, migrations, listing and challenge queries |
| `internal/verify` | SSRF-safe well-known fetching and schema validation |
| `internal/health` | Scheduled health checks, status transitions, backoff, metrics |
| `internal/search` | Public filters, keyset pages, filter-bound cursors (F04) |
| `internal/admin` | Operator auth, moderation, reports, admin cursors (F05) |
| `internal/ratelimit` | In-memory fixed-window abuse limits (F05) |
| `internal/federation` | Peer ingestion (F07) |
| `migrations` | Embedded forward-only SQL |
| `spec` | Pinned `huginn-protocol` `1.0.0-rc.1` snapshot |

## Boundaries

- Handlers do not contain SQL; they call store methods.
- Registry and verification code do not import Fiber.
- Signature verification happens before any database write.
- Every outbound fetch uses the SSRF-safe client, never raw `http.Get`.
- The flock never rewrites a signed URL; non-canonical input is rejected.
- Only public nest metadata is stored. No accounts, messages, media, tokens, or
  private keys.
- The flock is stateless apart from PostgreSQL; no local media or message
  storage.

## Request flow

1. Fiber middleware assigns/propagates `X-Request-ID`, sets
   `Huginn-Spec-Version`, logs the request, and recovers panics.
2. Per-source rate-limit middleware checks the applicable bucket before the
   handler or admin authentication runs. Over-limit requests stop at the shared
   `429 rate_limited` envelope with `Retry-After`.
3. The handler enforces `application/json`, the JSON body limit, and parses the
   untrusted body.
4. The registry validates the challenge binding and timestamp, verifies the
   Ed25519 signature over the documented canonical bytes, and only then
   consumes the challenge.
5. For register and update, the SSRF-safe client fetches
   `{url}/.well-known/huginn`, validates the schema, and compares `nest.id`,
   `nest.public_url`, and `public_key` with the signed action.
6. Admin routes resolve the bearer token to a principal and check the route's
   capability before any moderation query; every admin response is `no-store`.
7. The store applies the change in PostgreSQL inside a transaction, including
   its audit row for moderation changes.
8. The handler returns the RC JSON or the shared error envelope. Internal errors
   are logged with the request ID and returned as generic messages; secrets,
   signatures, tokens, report details, and bodies are never logged.

## Registration

- `POST /api/v1/challenges` returns a 43-character base64url challenge valid for
  300 seconds. Only its SHA-256 hash is stored.
- Challenges are bound to one action, nest ID, and canonical URL, and the
  number of live challenges per nest is bounded.
- Signed actions use exactly
  `huginn-flock-v1\n{action}\n{nest_id}\n{url}\n{challenge}\n{timestamp}`
  with no trailing newline.
- Registration creates a `listed` snapshot. Update replaces it and leaves it
  unchanged on a verification failure. Delete is idempotent after signature
  verification and rejects a delisted record with `409`.
- Key rotation happens in place. A URL change requires the current listing key;
  a URL and key cannot change in one action.

## Health checking

- The schedule is stored in PostgreSQL (`nests.next_check_at`), not process
  memory. A restart or a second replica resumes the same schedule.
- Each cycle claims due, non-delisted listings with `FOR UPDATE SKIP LOCKED`
  and a short lease, so workers and replicas never check the same record at
  once and a crashed worker's record becomes due again.
- Every check calls `internal/verify.Verify` with the stored nest ID, canonical
  URL, and public key. It revalidates the schema and identity through the same
  SSRF-safe client used at registration.
- Three consecutive failures move `listed` to `unreachable`; one success moves
  `unreachable` back to `listed`, refreshes `verified_at`/`last_seen_at`, and
  clears the failure state. Failures never delete a listing and never change a
  `delisted` record.
- Failed checks back off exponentially (2x, 4x, 8x the base interval, capped at
  24 hours). Success returns to the base interval.
- The checker polls every 30 seconds (or the base interval when shorter) and
  drains full batches immediately. It uses the configured worker pool and stops
  with the server context before the database pool closes.
- The base interval is advertised as `limits.health_check_interval_ms`.
  Process-local counters cover cycles, checks, successes, failures, status
  transitions, latency, and claimed queue depth; they are logged as structured
  summaries. A metrics endpoint is F08 work.
- `CheckNow` remains a store/service seam for an immediate check; the admin
  relist flow schedules by setting `next_check_at = now()` rather than blocking
  the operator response on a network fetch. There is no anonymous health-check
  endpoint.

## Search and discovery

- `GET /api/v1/nests` returns `listed` and `unreachable` records in the shared
  `{items, page}` envelope. Delisted records are excluded in SQL, never by
  post-filtering in the handler.
- Filters are `q`, repeatable `tag` and `feature`, and `api_version`. Repeated
  filters are ANDed. `q` is trimmed, limited to 200 characters, and treated as
  literal text: full-text terms plus escaped substring matching. It does not
  change ordering.
- Ordering is the protocol order: `name` (case-insensitive ascending),
  `last_seen`, or `created` (newest first), with `nest_id` ascending as the
  tie-breaker. There is no relevance ranking in v1.
- Pagination is keyset-based. `internal/store` returns `limit + 1` rows so
  `internal/search` can detect a further page without a count query. Cursors
  are opaque base64url JSON carrying the sort, a SHA-256 filter fingerprint, an
  expiry, and the last row's sort key. They are valid for 24 hours and bound to
  the exact filters and sort. `page.prev` is `null`; the endpoint is
  forward-only.
- `GET /api/v1/nests/{nest_id}` returns one public record and maps unknown and
  delisted IDs to the same `404 not_found`.
- The store query is fully parameterized; `ILIKE` patterns escape `%`, `_`, and
  the escape character. The FTS configuration is `simple`, with a generated
  `search_vector`, trigram GIN indexes, a JSONB feature index, an array API
  version index, and partial sort indexes for non-delisted rows. Real query
  plans and benchmark guidance live in `docs/performance.md`.

## Client integration

- The public discovery surface is `/.well-known/huginn-flock.json`,
  `GET /api/v1/nests`, and `GET /api/v1/nests/{nest_id}`. It requires no
  authentication, sets no cookies, and returns `Huginn-Spec-Version` and
  `X-Request-ID`. The well-known document is cacheable for 300 seconds.
- `/healthz` and `/readyz` are public and `no-store`. `/readyz` is the
  client-facing readiness signal; it returns `503 unavailable` when PostgreSQL
  is unreachable.
- CORS is intentionally not enabled. The reference client is native, so a
  browser `Origin` policy is not part of the flock contract. Browser tooling
  must use a same-origin proxy; a future browser client needs an explicit
  protocol and deployment decision rather than a wildcard.
- `docs/client-api.md` publishes the client walkthrough and examples. The
  normative machine-readable contract remains `spec/openapi/flock.v1.yaml`;
  the flock does not add an undocumented runtime OpenAPI endpoint that would
  have to resolve the snapshot's relative `$ref`s.
- `internal/e2e` drives the real HTTP app, registry, search, and SSRF-safe
  verifier against PostgreSQL and a fake loopback nest. The test covers
  challenge → signed register → search by text/tag/feature/API version →
  detail, and asserts delisted records return `404`.

## Admin and moderation

- Operator tokens are provisioned from configuration, hashed with SHA-256 at
  startup, and stored only as digests in `admin_tokens`. Removing a token from
  configuration revokes it on the next startup. An empty configuration disables
  the admin API; no default token exists.
- `internal/admin` resolves a bearer token by comparing every active digest in
  constant time. Full `admin` tokens may read and mutate; `read_only` tokens may
  only use the list endpoints. `internal/http` enforces `401`, `403`, and
  `Cache-Control: no-store` independently of the service.
- `GET /api/v1/admin/nests` lists every status, optionally filtered, newest
  first with `nest_id` as the tie-breaker. `PATCH /api/v1/admin/nests/{nest_id}`
  delists or relists. Relist clears failure state and sets `next_check_at` so
  the health worker verifies asynchronously. Both mutations write an
  `admin_audit` row in the same transaction.
- `POST /api/v1/nests/{nest_id}/reports` accepts public abuse reports for
  visible listings. Reasons are bounded snake_case tokens (unknown values
  accepted), details are bounded and never rendered, and unknown or delisted
  listings return `404 not_found`. The reporter address is HMAC-SHA256 hashed
  with a configured salt and never leaves the store. A second open report from
  the same source and listing inside 24 hours returns `429`.
- `GET /api/v1/admin/reports` lists the moderation queue and
  `PATCH /api/v1/admin/reports/{report_id}` moves a report between `open`,
  `resolved`, and `dismissed`, writing an audit row. Report rows survive listing
  deletion because there is no foreign key.
- Admin list pagination uses the same opaque `{items, page}` envelope with
  filter-bound, 24-hour cursors and `page.prev = null`.
- Per-source in-memory fixed-window limits cover registration, search/detail,
  reports (per source and per source plus listing), and admin requests. Limits
  are per process and reset on restart.

## Data model

`nests` holds the RC listing snapshot keyed by `nest_id`: canonical URL, name,
nullable description and icon, spec version, public key, API/gateway versions
and URLs, feature flags, optional limits and software, status, observation
timestamps, health failure counters, and `next_check_at`. It also carries a
generated `search_vector` and the search/filter/sort indexes added in
`0004_search`. `nest_tags` stores search tags. `registration_challenges` stores
hashed, expiring, single-use challenges bound to action and URL. `admin_tokens`
stores hashed operator tokens and capabilities; `admin_audit` stores the
internal moderation trail; `reports` stores abuse reports and deliberately has
no foreign key to `nests`. Later federation chunks add `peers` and
`peer_listings`. Delisted nests remain for audit but are excluded from public
search and from health claims.

## Configuration and lifecycle

- Config loads defaults, then optional TOML (`FLOCK_CONFIG`), then `FLOCK_*`
  environment overrides. Validation fails fast on unsafe values, including a
  non-HTTPS production `public_url` or loopback HTTP in production.
- `serve` waits for PostgreSQL up to `db_connect_timeout`, starts the health
  checker, starts Fiber with request timeouts, and drains both on SIGTERM for
  up to `shutdown_timeout`.
- Health checking is configured by `health_check_interval` (base schedule and
  advertised value), `health_check_workers` (concurrency), and
  `health_failure_threshold` (1 to 10, default 3).
- Admin tokens come from `[[admin_tokens]]` TOML entries or a single
  `FLOCK_ADMIN_TOKEN` environment override. `report_hash_salt` is required in
  production and may be generated per process in development. Per-minute and
  per-hour rate-limit values have validated defaults.
- `FLOCK_METRICS_ADDRESS` is empty by default (metrics disabled). When set, the
  process serves Prometheus metrics on a separate listener; the public API never
  exposes `/metrics`. Bind it to a private interface or firewall it.
- Proxy-header trust is off by default. `FLOCK_TRUST_PROXY=true` with an
  explicit `FLOCK_TRUSTED_PROXIES` IP/CIDR allowlist lets only those peers
  supply `X-Forwarded-For`; other peers keep their direct source address.
- `/healthz` is liveness; `/readyz` pings PostgreSQL and returns 503 on failure.
- `migrate` applies embedded SQL under a PostgreSQL advisory lock and records a
  SHA-256 checksum for each applied file in `schema_migrations`. Editing an
  applied migration is refused; add a new forward-only migration.

## Versioning

The vendored `huginn-protocol` snapshot is `1.0.0-rc.1`; `SPEC_VERSION` and
`internal/protocol.SpecVersion` must match, and a test verifies the snapshot
manifest hash. The public API is `/api/v1` and is additive-only.
`/.well-known/huginn-flock.json` advertises `spec_version`, the flock URL,
supported API versions, and feature flags. It is the RC shape, not a
placeholder. `docs/compatibility.md` records the operational flock/nest/client
matrix; the protocol document remains normative.
