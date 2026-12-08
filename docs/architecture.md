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
   |-- middleware: request ID, logging, recover, rate limits (later)
   |-- handlers: meta, registry (F02), search (F04), reports/admin (F05)
   |-- registry: signature + ownership proof (F02)
   |-- verify: SSRF-safe well-known client (F02/F03)
   |-- health: background checker (F03)
     |
     v
 PostgreSQL 18
```

## Packages

| Path | Responsibility |
|---|---|
| `cmd/flock` | CLI: `serve`, `migrate`, `version`; process lifecycle |
| `internal/config` | TOML + `FLOCK_*` environment configuration, validation |
| `internal/http` | Fiber app, routes, middleware, handlers |
| `internal/logging` | `log/slog` construction |
| `internal/store` | pgx pool, migrations, store methods |
| `internal/registry` | Signed registration and ownership proof (F02) |
| `internal/verify` | Well-known fetching through the SSRF-safe client (F02+) |
| `internal/health` | Background health checking (F03) |
| `internal/search` | Parameterized search queries (F04) |
| `internal/admin` | Admin authentication and moderation (F05) |
| `internal/federation` | Peer ingestion (F07) |
| `migrations` | Embedded forward-only SQL |
| `spec` | Pinned `huginn-protocol` snapshot |

## Boundaries

- Handlers do not contain SQL; they call store methods.
- Registry and verification code do not import Fiber.
- Signature verification happens before any database write.
- Every outbound fetch uses the SSRF-safe client, never raw `http.Get`.
- Search input is always bound as query parameters, never concatenated.
- Only public nest metadata is stored. No accounts, messages, media, tokens, or
  private keys.
- The flock is stateless apart from PostgreSQL; no local media or message
  storage.

## Request flow

1. Fiber middleware assigns/propagates `X-Request-ID`, logs the request, and
   recovers panics.
2. The handler validates and parses untrusted input.
3. Registry logic verifies the Ed25519 signature over the documented canonical
   bytes and then the nest well-known document through the SSRF-safe client.
4. The store applies the change in PostgreSQL.
5. The handler returns JSON. Internal errors are logged with the request ID and
   returned as generic messages; secrets and bodies are never logged.

## Data model

`nests` holds public metadata keyed by `nest_id`, with a unique URL.
`nest_tags` stores tags. `registration_challenges` stores single-use, expiring
challenge hashes. Later chunks add `reports`, `admin_audit`, `peers`, and
`peer_listings`. Delisted nests remain for audit but are excluded from search.

## Configuration and lifecycle

- Config loads defaults, then optional TOML (`FLOCK_CONFIG`), then `FLOCK_*`
  environment overrides. Validation fails fast on unsafe values.
- `serve` waits for PostgreSQL up to `db_connect_timeout`, starts Fiber with
  request timeouts, and drains on SIGTERM for up to `shutdown_timeout`.
- `/healthz` is liveness; `/readyz` pings PostgreSQL and returns 503 on failure.
- `migrate` applies embedded SQL under a PostgreSQL advisory lock.

## Versioning

The public API is `/api/v1` (only meta routes exist in F01) and is
additive-only. `/.well-known/huginn-flock.json` advertises the API version and
feature flags. Its final schema depends on the pinned protocol snapshot; until
then the shape is provisional.
