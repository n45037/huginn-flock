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
   |-- handlers: meta, registry (F02), search (F04), reports/admin (F05)
   |-- registry: challenge + Ed25519 ownership proof (F02)
   |-- verify: SSRF-safe well-known client (F02)
   |-- health: scheduled worker pool, transitions, metrics (F03)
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
| `internal/nesturl` | Canonical nest URL validation; never rewrites input |
| `internal/protocol` | Pinned protocol version constants |
| `internal/registry` | Challenges, canonical bytes, signed register/update/delete |
| `internal/store` | pgx pool, migrations, listing and challenge queries |
| `internal/verify` | SSRF-safe well-known fetching and schema validation |
| `internal/health` | Scheduled health checks, status transitions, backoff, metrics |
| `internal/search` | Parameterized search queries (F04) |
| `internal/admin` | Admin authentication and moderation (F05) |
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
2. The handler enforces `application/json`, the JSON body limit, and parses the
   untrusted body.
3. The registry validates the challenge binding and timestamp, verifies the
   Ed25519 signature over the documented canonical bytes, and only then
   consumes the challenge.
4. For register and update, the SSRF-safe client fetches
   `{url}/.well-known/huginn`, validates the schema, and compares `nest.id`,
   `nest.public_url`, and `public_key` with the signed action.
5. The store applies the change in PostgreSQL inside a transaction.
6. The handler returns the RC listing JSON or the shared error envelope.
   Internal errors are logged with the request ID and returned as generic
   messages; secrets, signatures, and bodies are never logged.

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
- `CheckNow` and the store trigger are the seam for the F05 admin relist
  action. There is no anonymous health-check endpoint.

## Data model

`nests` holds the RC listing snapshot keyed by `nest_id`: canonical URL, name,
nullable description and icon, spec version, public key, API/gateway versions
and URLs, feature flags, optional limits and software, status, observation
timestamps, health failure counters, and `next_check_at`. `nest_tags` stores
search tags. `registration_challenges` stores hashed, expiring, single-use
challenges bound to action and URL. Later chunks add `reports`, `admin_audit`,
`peers`, and `peer_listings`. Delisted nests remain for audit but are excluded
from public search and from health claims.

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
- `/healthz` is liveness; `/readyz` pings PostgreSQL and returns 503 on failure.
- `migrate` applies embedded SQL under a PostgreSQL advisory lock.

## Versioning

The vendored `huginn-protocol` snapshot is `1.0.0-rc.1`; `SPEC_VERSION` and
`internal/protocol.SpecVersion` must match, and a test verifies the snapshot
manifest hash. The public API is `/api/v1` and is additive-only.
`/.well-known/huginn-flock.json` advertises `spec_version`, the flock URL,
supported API versions, and feature flags. It is the RC shape, not a
placeholder.
