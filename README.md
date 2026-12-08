# Huginn Flock

A replaceable public discovery service for self-hosted Huginn nests.
A flock stores only public nest metadata: signed listings, health status, and
search. It is never in the message or media path, and anyone can run their own.

**Status:** F01 foundation. Meta endpoints and PostgreSQL are working;
registration, health checking, search, and moderation land in F02–F05. The
protocol snapshot is not published yet, so the well-known document shape is
provisional.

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

## API (F01)

| Method | Path | Purpose |
|---|---|---|
| GET | `/healthz` | Liveness; does not touch PostgreSQL |
| GET | `/readyz` | Readiness; 503 when PostgreSQL is unreachable |
| GET | `/.well-known/huginn-flock.json` | Flock name, API version, feature flags |

Later chunks add the signed registry, search, reports, and admin routes from
the pinned protocol spec.

## Commands

```bash
make dev        # run flock locally (run make migrate first)
make build      # build bin/flock
make test       # go test ./...
make lint       # go vet + golangci-lint
make check      # lint + test + build
make migrate    # apply embedded migrations
make sync-spec  # refresh the pinned protocol snapshot
make tools      # install golangci-lint
docker compose up -d postgres   # database only
```

`make test-integration` runs the PostgreSQL migration test and requires
`TEST_DATABASE_URL` (the test creates and drops a temporary schema).

## Repository layout

```text
cmd/flock/          CLI: serve, migrate, version
internal/config/    TOML + FLOCK_* config
internal/http/      Fiber routes, middleware, handlers
internal/store/     pgx pool, migrations, queries
internal/logging/   slog setup
migrations/         embedded forward-only SQL
spec/               pinned huginn-protocol snapshot (placeholder)
docs/               plan, progress, architecture, security, deployment, ADRs
plans/              one chunk per session
```

Read `AGENTS.md` before changing code. The protocol repository is normative;
this repo must not invent wire fields or signature formats.

## Security

- Every outbound nest fetch must use the SSRF-safe client, never `http.Get`.
- Signatures are verified before any write.
- Only public metadata is stored; no accounts, messages, media, or tokens.
- Admin tokens are hashed at rest; no default credential is shipped.
- Never commit secrets, dumps, or production data.

See `docs/security.md` for the full model and `docs/deployment.md` for TLS,
migrations, and backups.

## License

No license has been selected for this repository yet.
