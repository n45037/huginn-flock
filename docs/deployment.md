# Deployment — Huginn Flock

The flock is a single Go binary plus PostgreSQL 18. It stores only public nest
metadata. TLS is terminated by a reverse proxy; the binary serves plain HTTP on
a private interface.

## Local compose

```bash
cp .env.example .env
docker compose up -d --build
curl -fsS localhost:8081/healthz
curl -fsS localhost:8081/readyz
curl -fsS localhost:8081/.well-known/huginn-flock.json
```

Compose starts PostgreSQL, runs the one-shot `migrate` service, then starts
`flock`. The `flock` service is healthy only when `/readyz` can reach
PostgreSQL. Data lives in the `flock-pgdata` volume. The default credentials in
`.env.example` are development-only.

Set `FLOCK_PUBLIC_URL` to the canonical URL clients use for this flock; it is
advertised in `/.well-known/huginn-flock.json` and forms the API base URL. Set
`FLOCK_DESCRIPTION` and `FLOCK_HEALTH_CHECK_INTERVAL` if the defaults do not
fit. The health checker uses `FLOCK_HEALTH_CHECK_WORKERS` (default 4) and
`FLOCK_HEALTH_FAILURE_THRESHOLD` (default 3, allowed 1–10). The advertised
`limits.health_check_interval_ms` is the base interval; failed checks back off
exponentially up to 8x, capped at 24 hours.
`FLOCK_ALLOW_LOOPBACK_HTTP` must stay `false` outside local development:
it permits SSRF-policy exceptions for loopback nests.

Admin moderation requires at least one operator token. Generate one and put it
in the environment or a secret manager; never commit it:

```bash
openssl rand -base64 48
export FLOCK_ADMIN_TOKEN='<generated token>'
export FLOCK_REPORT_HASH_SALT='<another generated secret>'
```

`FLOCK_ADMIN_TOKEN` always grants full `admin` capability. For multiple or
read-only tokens, use a TOML file:

```toml
[[admin_tokens]]
token = "<generated full token>"
label = "primary"
capabilities = ["admin"]

[[admin_tokens]]
token = "<generated read-only token>"
label = "dashboards"
capabilities = ["read_only"]
```

Tokens are hashed into `admin_tokens` at startup; removing one from
configuration revokes it on the next start. An empty set disables the admin
API. `report_hash_salt` is required when `FLOCK_ENV=production`; in development
the process generates an ephemeral salt when it is unset. Rate limits default to
120 search/min, 30 registration/min, 20 reports/hour, 3 reports per source and
listing/hour, and 60 admin/min; tune them with the `FLOCK_RATE_LIMIT_*`
variables.

Without Docker:

```bash
export FLOCK_DATABASE_URL='postgres://flock:flock-dev-only@localhost:5432/flock?sslmode=disable'
go run ./cmd/flock migrate
go run ./cmd/flock serve
```

## Migrations

- Migrations are embedded, forward-only SQL files in `migrations/`.
- Run `flock migrate` (or `make migrate`) before starting a new binary. The
  server never migrates automatically.
- The migrator takes a PostgreSQL advisory lock, so concurrent deploys are
  safe: one replica applies, the rest no-op.
- `0002_registry` reshapes the F01 placeholder tables into the RC listing
  model. F01 exposed no write endpoints, so the tables are expected to be
  empty; the migration still converts any accidental rows. Back up first, as
  with any schema change.
- `0003_health` adds `next_check_at` and the due index. Existing listings
  become due immediately; the checker claims them in batches.
- `0004_search` creates the trusted `pg_trgm` extension in `public`, a
  generated `search_vector`, and the FTS, trigram, filter, and sort indexes.
  The migration role must be allowed to create trusted extensions, or the
  operator must pre-create `pg_trgm` in `public` before migrating. Index
  creation can take a lock on a large existing table; schedule it accordingly.
- `0005_search_last_seen` backfills missing `last_seen_at` values from
  `created_at` and makes the column `NOT NULL`, so the `last_seen` keyset order
  is total and cursors cannot skip a page.
- `0006_admin` adds `admin_tokens`, `admin_audit`, `reports`, the report and
  audit indexes, and the admin listing order index. It has no foreign keys from
  reports to nests, so deleting a listing does not delete moderation history.
  After migrating, set an admin token before starting the server or the admin
  API stays disabled.
- `schema_migrations` stores a SHA-256 checksum for every applied migration.
  Editing an applied file is refused; add a new forward-only migration instead.
  Databases created before checksums existed are backfilled once on the next
  `flock migrate`, with a warning.
- Never edit an applied migration; add a new file. Restoring a backup is the
  rollback path.
- Back up before any destructive migration:

```bash
FLOCK_DATABASE_URL='postgres://flock:...@localhost:5432/flock' make backup
```

The script writes a mode-0600 custom dump to `$FLOCK_BACKUP_DIR` or
`$HOME/flock-backups` and prints its path. To restore into a verified empty
database:

```bash
FLOCK_DATABASE_URL='postgres://flock:...@localhost:5432/flock_restored' \
FLOCK_RESTORE_CONFIRM=restore \
make restore DUMP=/secure/backups/flock-YYYYmmdd-HHMMSS.dump
```

Restore is destructive (`--clean --if-exists --single-transaction`). Never point
it at the source database or a production database without a verified backup.
Keep dumps outside the repository and encrypt them at rest.

## TLS

Terminate TLS at a reverse proxy and forward to the flock's loopback or private
address. Example Caddy site block:

```caddyfile
flock.example.com {
    encode zstd gzip
    reverse_proxy 127.0.0.1:8081
}
```

Requirements:

- HTTPS only for the public listener; redirect plain HTTP to HTTPS at the proxy.
- Set `FLOCK_PUBLIC_URL=https://flock.example.com` so the well-known document
  and API base URL match the proxy host.
- Set request and response size limits at the proxy as well as in the app.
- Do not expose PostgreSQL or the admin surface beyond private networking.
- The flock does not need client certificates for public discovery routes.
- Outbound well-known fetches use the in-process SSRF-safe client with proxies
  disabled. Keep `FLOCK_ALLOW_LOOPBACK_HTTP=false` so the client cannot reach
  loopback or private addresses.

## Client access

- `/.well-known/huginn-flock.json`, `GET /api/v1/nests`, and
  `GET /api/v1/nests/{nest_id}` are public, unauthenticated, and set no
  cookies. The well-known document is cacheable for 300 seconds; listing
  responses are not cached by the flock.
- `/healthz` and `/readyz` are public and `no-store`. The native client should
  use `/readyz` before treating a configured flock as usable.
- CORS is not enabled. The reference client is native and does not send a
  browser `Origin`; enabling a wildcard would add browser attack surface that
  the protocol does not define. Browser-based tooling should use a same-origin
  proxy. If a browser client becomes a requirement, allowlist explicit origins
  at the reverse proxy or application layer instead of adding `*`.
- Source-based rate limits use the direct peer by default. If a reverse proxy
  overwrites `X-Forwarded-For`, set `FLOCK_TRUST_PROXY=true` and list the exact
  proxy IPs/CIDRs in `FLOCK_TRUSTED_PROXIES` (comma-separated). Never enable
  trust for a broad private range unless every address in it is a proxy. The
  flock ignores forwarding headers from peers outside the allowlist.

## Operations

- Health: `/healthz` is liveness and does not touch PostgreSQL; `/readyz`
  checks the pool and returns `503` when the database is unreachable.
- Nest health: the checker runs with `serve`. It claims due listings from
  `nests.next_check_at`, verifies each well-known document, and moves records
  between `listed` and `unreachable`. Three consecutive failures mark a record
  unreachable; one success restores it. Failures never delete a listing, and a
  delisted record is never changed.
- Public search: `GET /api/v1/nests` serves `listed` and `unreachable` records
  with `q`, `tag`, `feature`, `api_version`, `sort`, `limit`, and `cursor`.
  `GET /api/v1/nests/{nest_id}` serves one public record. Delisted records are
  absent from both. Cursors expire after 24 hours; clients restart the walk
  without one.
- Development seed data: after `flock migrate`, run `make seed` (or
  `scripts/seed-dev.sh`) with `FLOCK_DATABASE_URL` set to insert four public
  demo listings and one delisted record. The script refuses to run with
  `FLOCK_ENV=production`.
- Public reports: `POST /api/v1/nests/{nest_id}/reports` accepts a bounded
  `reason` and optional `details`, hashes the source address with
  `report_hash_salt`, and returns `201`. Unknown and delisted listings return
  `404`; a second open report from the same source and listing inside 24 hours
  returns `429`.
- Admin: `GET /api/v1/admin/nests`, `PATCH /api/v1/admin/nests/{nest_id}`,
  `GET /api/v1/admin/reports`, and `PATCH /api/v1/admin/reports/{report_id}`
  require `Authorization: Bearer <token>` and always answer `no-store`.
  Delist is immediate; relist resets failure state and schedules an
  asynchronous health check. Every mutation writes `admin_audit`; inspect it
  with SQL, because v1 exposes no audit endpoint.
- To force a re-check manually without the admin API, make the record due and
  wait for the next poll:
  `UPDATE nests SET next_check_at = now() WHERE nest_id = 'nst_...';`
- Health logs: a `health cycle complete` entry reports claimed, checked,
  success and failure counts, and average latency. Per-nest failures log the
  nest ID, new status, failure count, and fetch error. No tokens or request
  bodies are logged.
- Security headers: every response carries `X-Content-Type-Options: nosniff`,
  `X-Frame-Options: DENY`, `Referrer-Policy: no-referrer`, and a JSON-safe
  `Content-Security-Policy`.
- Rate-limit headers: limited routes send `X-RateLimit-Limit`,
  `X-RateLimit-Remaining`, and `X-RateLimit-Reset`; `429` also sends
  `Retry-After`.
- Metrics: set `FLOCK_METRICS_ADDRESS=127.0.0.1:9090` (or another private
  interface) to serve Prometheus metrics on a separate listener. The default is
  disabled. The endpoint exposes HTTP request counts/latency/in-flight, build
  information, Go/process metrics, and health-check counters. Never publish the
  metrics port through the public reverse proxy.
- Logs: JSON in production via `FLOCK_LOG_FORMAT=json`; request logs contain
  method, path, status, duration, IP, and request ID, never tokens or bodies.
- Shutdown: SIGTERM drains connections for up to `shutdown_timeout`.
- Backups: nightly `pg_dump` plus volume snapshots; test restores regularly.
- Configuration: TOML via `FLOCK_CONFIG`, overridden by `FLOCK_*` environment
  variables. The database URL belongs in the environment or a secret manager.
- Protocol snapshot: `spec/` is the vendored `huginn-protocol` `1.0.0-rc.1`
  snapshot. Do not edit it by hand; update the protocol repository and run
  `make sync-spec`. The recorded manifest hash lives in `spec/SPEC_SOURCE`.
- Contract check: with the protocol repository checked out beside this one, run
  `node ../protocol/scripts/contract-check.mjs --spec spec`.

## Production checklist

- [ ] Generate a unique PostgreSQL password and store it in a secret manager.
- [ ] Set `FLOCK_ENV=production` and `FLOCK_LOG_FORMAT=json`.
- [ ] Set `FLOCK_PUBLIC_URL` to the canonical HTTPS URL.
- [ ] Provision at least one high-entropy `FLOCK_ADMIN_TOKEN` (or a TOML
  `[[admin_tokens]]` set) and a unique `FLOCK_REPORT_HASH_SALT`; both belong in
  a secret manager.
- [ ] Keep `FLOCK_ALLOW_LOOPBACK_HTTP=false`.
- [ ] If `FLOCK_METRICS_ADDRESS` is set, bind it to a private interface and
  firewall it; never proxy `/metrics` through the public hostname.
- [ ] Restrict `/api/v1/admin` to private networking and review the default
  per-source rate limits for the expected traffic. If the flock sits behind a
  reverse proxy, set `FLOCK_TRUST_PROXY=true` and an explicit
  `FLOCK_TRUSTED_PROXIES` IP/CIDR allowlist; otherwise limits key on the proxy
  address.
- [ ] Run `flock migrate` as a deploy step and confirm exit status 0.
- [ ] Confirm the migration role can create `pg_trgm` in `public`, or
  pre-create the extension before applying `0004_search`.
- [ ] Tune `FLOCK_HEALTH_CHECK_INTERVAL`, workers, and failure threshold to the
  flock size; keep the protocol default threshold of 3 unless there is a reason.
- [ ] Verify `pg_dump`/restore and the backup retention policy.
- [ ] Terminate TLS at the proxy and restrict PostgreSQL to private networks.
- [ ] Confirm no `.env`, `flock.toml`, dumps, or tokens are committed.
