# Huginn Flock

A replaceable public discovery service for self-hosted Huginn nests.
A flock stores only public nest metadata: signed listings, health status, and
search. It is never in the message or media path, and anyone can run their own.

**Status:** F08 hardening and release. The flock vendors `huginn-protocol`
`1.0.0-rc.1`, serves the RC well-known document, accepts signed register,
update, and delete actions, continuously health-checks listings through the
SSRF-safe client, serves the public search/detail API with FTS, trigram
matching, filters, and opaque cursors, offers public abuse reports,
hashed-token admin moderation, an internal audit trail, and per-source rate
limits, publishes a client guide and compatibility matrix, and adds private
Prometheus metrics, migration checksums, backup/restore tooling, benchmarks,
security headers, trusted-proxy support, and a release gate. Federation is
deferred post-v1.

## Quick start

With Docker (PostgreSQL 18 + migrations + flock):

```bash
cp .env.example .env
docker compose up -d --build
curl -fsS localhost:8081/healthz
curl -fsS localhost:8081/readyz
curl -fsS localhost:8081/.well-known/huginn-flock.json
```

From source, against PostgreSQL 18:

```bash
export FLOCK_DATABASE_URL='postgres://flock:flock-dev-only@localhost:5432/flock?sslmode=disable'
go run ./cmd/flock migrate
go run ./cmd/flock serve
```

Configuration can also come from TOML: copy `flock.example.toml` to
`flock.toml` and set `FLOCK_CONFIG=flock.toml`. `FLOCK_*` environment variables
override TOML values.

## API (v1)

| Method | Path | Purpose |
|---|---|---|
| GET | `/healthz` | Liveness; does not touch PostgreSQL |
| GET | `/readyz` | Readiness; 503 when PostgreSQL is unreachable |
| GET | `/.well-known/huginn-flock.json` | RC flock discovery document |
| POST | `/api/v1/challenges` | Issue a 300-second, single-use challenge |
| POST | `/api/v1/nests` | Register a signed listing |
| GET | `/api/v1/nests` | Search public listings |
| GET | `/api/v1/nests/{nest_id}` | Fetch one public listing |
| PUT | `/api/v1/nests/{nest_id}` | Update a signed listing |
| DELETE | `/api/v1/nests/{nest_id}` | Delete a signed listing (body required) |
| POST | `/api/v1/nests/{nest_id}/reports` | File a public abuse report |
| GET | `/api/v1/admin/nests` | List listings for moderation |
| PATCH | `/api/v1/admin/nests/{nest_id}` | Delist or relist a listing |
| GET | `/api/v1/admin/reports` | List abuse reports |
| PATCH | `/api/v1/admin/reports/{report_id}` | Resolve, dismiss, or reopen a report |

Admin routes require `Authorization: Bearer <token>` and return
`Cache-Control: no-store`. A missing or invalid token returns `401`; a valid
read-only token receives `403` from mutation routes. Every admin mutation writes
an internal `admin_audit` row. The public report endpoint never returns reporter
identity, and a second open report from the same source and listing inside 24
hours returns `429`.

```bash
curl -i -X POST localhost:8081/api/v1/nests/nst_01ARZ3NDEKTSV4RRFFQ69G5FAV/reports \
  -H 'Content-Type: application/json' \
  -d '{"reason":"spam","details":"Unrelated listing."}'
curl -i localhost:8081/api/v1/admin/nests -H "Authorization: Bearer $FLOCK_ADMIN_TOKEN"
curl -i -X PATCH localhost:8081/api/v1/admin/nests/nst_01ARZ3NDEKTSV4RRFFQ69G5FAV \
  -H "Authorization: Bearer $FLOCK_ADMIN_TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"listed":false,"reason":"Repeated impersonation reports."}'
```

Generate an admin token with `openssl rand -base64 48`; never commit it.
Tokens are hashed in PostgreSQL and can be revoked by removing them from
configuration and restarting. `FLOCK_REPORT_HASH_SALT` is required in
production. Per-source limits cover registration, search, reports, and admin
requests and answer `429 rate_limited` with `Retry-After`.

The canonical signing bytes, challenge binding, status values, and error
envelope are defined in `spec/docs/flock.md` and `spec/docs/errors.md`. Public
list and detail responses follow `spec/schemas/flock/listing*.yaml`; delisted
records return `404`.

Search accepts `q`, repeatable `tag` and `feature`, `api_version`, `sort`
(`name`, `last_seen`, `created`), `limit` (1–100, default 50), and an opaque
`cursor`. Repeated filters are ANDed. Cursors expire after 24 hours and are
bound to the exact filters and sort.

```bash
curl -fsS 'localhost:8081/api/v1/nests?q=gaming&sort=last_seen&limit=10'
curl -fsS 'localhost:8081/api/v1/nests?tag=community&feature=media&api_version=v1'
curl -fsS 'localhost:8081/api/v1/nests/nst_01ARZ3NDEKTSV4RRFFQ69G5FAV'
```

## Client integration

See [`docs/client-api.md`](docs/client-api.md) for the client-facing guide:
discovery, health endpoints, search filters and cursor walks, error and retry
behavior, and the trust rule that a listing must be verified directly with the
nest. The normative OpenAPI document is
[`spec/openapi/flock.v1.yaml`](spec/openapi/flock.v1.yaml); generated or
hand-written client types should come from the pinned snapshot. The
flock/nest/client version matrix is in
[`docs/compatibility.md`](docs/compatibility.md).

Search benchmarks, load-test guidance, and real query plans are in
[`docs/performance.md`](docs/performance.md). Release gating, tagging, image
publication, and rollback are in [`docs/release.md`](docs/release.md).

Insert development demo listings with `make seed` after migrating.

The health checker runs with `serve` and re-verifies every listed nest through
the same SSRF-safe client. Three consecutive failures move a listing to
`unreachable`; one success restores it. Failures never delete a listing and
never change a delisted record. The base interval is advertised in
`limits.health_check_interval_ms`; failed checks back off exponentially.

The flock fetches `{url}/.well-known/huginn` through the SSRF-safe client. Plain
HTTP loopback nests work only when `FLOCK_ALLOW_LOOPBACK_HTTP=true`; never set
that in production.

## Commands

```bash
make dev        # run flock locally (run make migrate first)
make build      # build bin/flock
make test       # go test ./...
make test-integration  # PostgreSQL store, health, and e2e tests
make bench      # PostgreSQL search benchmarks (manual)
make load-test  # hey against a running flock (URL=... optional)
make lint       # go vet + golangci-lint
make check      # lint + test + build
make docker-build  # build the container image (VERSION=..., REVISION=...)
make release-check  # full release gate (clean tree, tests, contract, Docker)
make migrate    # apply embedded migrations
make seed       # insert development demo listings (never production)
make backup     # write a custom PostgreSQL dump (OUT=dir optional)
make restore    # restore a dump (DUMP=path, FLOCK_RESTORE_CONFIRM=restore)
make sync-spec  # refresh the full pinned protocol snapshot
make contract-check  # verify spec/ against the sibling protocol checkout
make tools      # install golangci-lint
docker compose up -d postgres   # database only
```

`make test-integration` runs the PostgreSQL store and health integration tests
plus the end-to-end register → search → fetch client flow, and requires
`TEST_DATABASE_URL` (each test creates and drops a temporary schema).

## Repository layout

```text
cmd/flock/          CLI: serve, migrate, version
internal/admin/     operator auth, moderation, reports, admin cursors
internal/config/    TOML + FLOCK_* config
internal/e2e/       end-to-end client flow integration tests
internal/http/      Fiber routes, middleware, handlers
internal/id/        ULID generation and validation
internal/health/    scheduled health checks and backoff
internal/nesturl/   canonical nest URL validation
internal/protocol/  pinned protocol version constants
internal/ratelimit/ in-memory fixed-window abuse limits
internal/registry/  challenge, signature, register, update, delete
internal/search/    filters, keyset pages, opaque cursors
internal/store/     pgx pool, migrations, queries
internal/verify/    SSRF-safe well-known client
internal/logging/   slog setup
migrations/         embedded forward-only SQL
scripts/            backup, restore, protocol sync, and development seed helpers
spec/               pinned huginn-protocol 1.0.0-rc.1 snapshot
docs/               plan, progress, architecture, security, deployment, ADRs
plans/              one chunk per session
```

Read `AGENTS.md` before changing code. The protocol repository is normative;
this repo must not invent wire fields or signature formats.

## Security

- Every outbound nest fetch must use the SSRF-safe client, never `http.Get`.
- Signatures are verified before any write; challenges are hashed at rest.
- Only public metadata is stored; no accounts, messages, media, or tokens.
- Admin tokens are hashed at rest; no default credential is shipped.
- Never commit secrets, dumps, or production data.
- `FLOCK_ALLOW_LOOPBACK_HTTP` is a development-only escape hatch.

See `docs/security.md` for the full model and `docs/deployment.md` for TLS,
migrations, and backups.

## License

AGPL-3.0-or-later. See `LICENSE`.
