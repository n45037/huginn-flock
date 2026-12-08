# Huginn Flock

A replaceable public discovery service for self-hosted Huginn nests.
A flock stores only public nest metadata: signed listings, health status, and
search. It is never in the message or media path, and anyone can run their own.

**Status:** F04 search. The flock vendors `huginn-protocol`
`1.0.0-rc.1`, serves the RC well-known document, accepts signed register,
update, and delete actions, continuously health-checks listings through the
SSRF-safe client, and serves the public search/detail API with FTS, trigram
matching, filters, and opaque cursors. Reports and admin moderation land in F05.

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

## API (F02–F04)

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
make lint       # go vet + golangci-lint
make check      # lint + test + build
make migrate    # apply embedded migrations
make seed       # insert development demo listings (never production)
make sync-spec  # refresh the full pinned protocol snapshot
make contract-check  # verify spec/ against the sibling protocol checkout
make tools      # install golangci-lint
docker compose up -d postgres   # database only
```

`make test-integration` runs the PostgreSQL store and health integration tests
and requires `TEST_DATABASE_URL` (each test creates and drops a temporary
schema).

## Repository layout

```text
cmd/flock/          CLI: serve, migrate, version
internal/config/    TOML + FLOCK_* config
internal/http/      Fiber routes, middleware, handlers
internal/id/        ULID generation and validation
internal/health/    scheduled health checks and backoff
internal/nesturl/   canonical nest URL validation
internal/protocol/  pinned protocol version constants
internal/registry/  challenge, signature, register, update, delete
internal/search/    filters, keyset pages, opaque cursors
internal/store/     pgx pool, migrations, queries
internal/verify/    SSRF-safe well-known client
internal/logging/   slog setup
migrations/         embedded forward-only SQL
scripts/            protocol sync and development seed helpers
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
