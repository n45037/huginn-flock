# F08 — Hardening and release

Status: in progress
Goal: make the flock operable and releasable. Add Prometheus metrics and a
separate metrics listener, migration checksum safety, backup/restore tooling,
search benchmarks and query-plan documentation, security headers and trusted
proxy support, rate-limit headers, and a release check. F07 federation stays
deferred as post-v1; do not add it here.
Prerequisites: F06 complete. F07 recorded as blocked on the protocol. `make
check` green. PostgreSQL 18 and Docker reachable.
Read first: `AGENTS.md`, `docs/PLAN.md`, `docs/PROGRESS.md`,
`spec/docs/conventions.md` sections 1 and 11, `docs/architecture.md`,
`docs/security.md`, `docs/deployment.md`, `internal/store/migrate.go`,
`internal/http/server.go`, `internal/health/health.go`, `internal/ratelimit/`,
`Dockerfile`, `Makefile`, `plans/07-federation.md`, this file.

## Tasks (5 max)

- [x] **Task 1 — Prometheus metrics and a private metrics listener.**
  Add `internal/metrics` with a Prometheus registry, request
  counters/latency/in-flight gauges, build info, and health-check gauges.
  Add `FLOCK_METRICS_ADDRESS` (default empty = disabled) and serve `/metrics`
  on a separate `net/http` listener so the public API never exposes metrics.
  Wire request metrics into the Fiber middleware and update health gauges from
  `health.MetricsSnapshot` on a bounded ticker. Validate the address, make the
  listener shut down with the server, and test the exposition, request labels,
  health snapshot updates, and disabled default. Update architecture,
  deployment, and configuration docs.

- [x] **Task 2 — Migration checksums and backup/restore tooling.**
  Extend `schema_migrations` with a SHA-256 `checksum` column (idempotently, so
  existing databases upgrade in place). Record a checksum for each applied
  migration and refuse to start if a previously applied migration file changed;
  backfill a null checksum once for databases created before this change and
  log a warning. Add `scripts/backup.sh` and `scripts/restore.sh` with the AGPL
  header, `umask 077`, explicit confirmation for restore, and `pg_dump`/
  `pg_restore` custom-format commands. Add `make backup`/`make restore` and
  shell syntax checks in `make lint`. Tests cover checksum mismatch, backfill,
  and idempotent reruns. Document the backup/restore runbook.

- [x] **Task 3 — Search benchmarks, load test, and query plans.**
  Add PostgreSQL-backed benchmarks for the three search sorts and the main
  text/tag/feature filters, seeded through a test schema. Add a
  `scripts/load-test.sh` wrapper for `hey` with clear instructions when it is
  missing, plus a `make bench` target. Capture real `EXPLAIN (ANALYZE,
  BUFFERS)` plans for the primary queries and write `docs/performance.md`
  covering expected index use, query shapes, load-test method, and the
  single-process rate-limit caveat. Do not change the search contract.

- [ ] **Task 4 — Security headers, trusted proxies, and rate-limit headers.**
  Add a security-header middleware (`X-Content-Type-Options: nosniff`,
  `X-Frame-Options: DENY`, `Referrer-Policy: no-referrer`, and a JSON-safe
  `Content-Security-Policy`). Add optional trusted-proxy configuration
  (`FLOCK_TRUST_PROXY`, `FLOCK_TRUSTED_PROXIES`) wired to Fiber's
  `TrustProxyConfig`, with IP/CIDR validation and a documented default of no
  trust. Extend the limiter with a decision that exposes limit, remaining, and
  reset so middleware can set `X-RateLimit-Limit`,
  `X-RateLimit-Remaining`, and `X-RateLimit-Reset` on every limited route and
  keep `Retry-After` on `429`. Test header values, proxy validation, spoofed
  `X-Forwarded-For` when trust is off, and trusted-proxy behavior. Update the
  security and deployment docs.

- [ ] **Task 5 — Release workflow, Docker polish, verification, and hand-off.**
  Add `scripts/release-check.sh` and `make release-check`: clean tree, version
  and protocol consistency, `make check`, PostgreSQL integration, race suite,
  contract check, and a Docker build. Add OCI image labels, a Docker
  `HEALTHCHECK`, and a `docs/release.md` runbook covering tagging, image
  publication, rollback, and the federation deferral. Update README, PLAN, and
  PROGRESS; run the full suite and a live metrics/security smoke; commit each
  task with a conventional message.

## Design notes

- **Metrics are operational, not protocol.** They live on a separate listener
  and never appear in the public OpenAPI. Default is disabled; an operator must
  set `FLOCK_METRICS_ADDRESS` (for example `127.0.0.1:9090`) and keep it on a
  private interface. The public app keeps its existing routes.
- **Request label cardinality.** Record method, route pattern, and status, not
  raw paths or query strings. Unmatched requests use a fixed `unmatched`
  route label. Never label by IP, nest ID, token, or cursor.
- **Migration checksums.** The migrator is the only place that can enforce
  "applied migrations are immutable." Existing databases get a one-time
  backfill because the previous table had no checksum; a later edit fails
  loudly. Add no new migration file for this metadata change; it is part of the
  migrator's bootstrap table.
- **Backups are operator tooling.** The scripts never embed credentials, never
  write inside the repository by default, and refuse restore without an explicit
  confirmation variable. A dump is not a migration rollback substitute.
- **Benchmarks are not CI gates.** They require PostgreSQL and seed a
  disposable schema; `make bench` is manual. `make check` stays fast and
  deterministic. Load tests are documented, not run in CI.
- **Trusted proxies are opt-in.** Default behavior remains `c.IP()` from the
  direct peer, so spoofed forwarding headers cannot bypass source limits.
  Operators must list explicit proxy IPs/CIDRs; `Private`/`Loopback` blanket
  trust is not enabled implicitly.
- **Rate-limit headers follow the protocol convention.** They are additive;
  existing clients ignore them. The reset is Unix epoch seconds and the
  remaining value never goes below zero.
- **Release check is a gate, not a publisher.** It verifies the tree and builds
  the image. Tagging and pushing remain manual steps after review.
- **F07 stays deferred.** v1 advertises `features.federation: false`; F08 must
  not change that field or add peer code.

## Acceptance criteria

- Metrics are disabled by default, never appear on the public listener, and
  expose request, latency, in-flight, build, and health values on the configured
  private address.
- An applied migration whose file changed fails loudly; an existing database is
  backfilled once and then protected; reruns stay idempotent.
- Backup and restore scripts are syntactically checked, require explicit
  confirmation for restore, and are documented in the deployment runbook.
- Search benchmarks run against a disposable schema; `docs/performance.md`
  contains real query plans for the documented sorts/filters and does not
  claim a contract change.
- Security headers are present on API responses; trusted proxies are opt-in and
  validated; spoofed forwarding headers are ignored by default; rate-limit
  headers match the limiter decision and `Retry-After` remains on `429`.
- `make release-check` validates the tree, protocol consistency, tests,
  integration/race suites, contract check, and Docker build.
- `make check`, `TEST_DATABASE_URL=... make test-integration`,
  `TEST_DATABASE_URL=... go test -race -count=1 ./...`, the protocol contract
  check, and a live smoke pass.
- `docs/PROGRESS.md` contains a complete hand-off; every source file has the
  AGPL header; `features.federation` remains `false`.

## Verification

- `make check`
- `TEST_DATABASE_URL='postgres://flock:flock-dev-only@localhost:5432/flock?sslmode=disable' make test-integration`
- `TEST_DATABASE_URL='postgres://flock:flock-dev-only@localhost:5432/flock?sslmode=disable' go test -race -count=1 ./...`
- `node ../protocol/scripts/contract-check.mjs --spec spec`
- `make bench` (PostgreSQL; manual)
- `FLOCK_METRICS_ADDRESS=127.0.0.1:19090 ./bin/flock serve` then
  `curl -fsS 127.0.0.1:19090/metrics`
- `curl -si localhost:8081/healthz` and inspect security/rate-limit headers
- `make release-check`
- `docker build -t huginn-flock:release-check .`
- `git diff --check`

## Stop rule

Do not start a new chunk. Update `docs/PROGRESS.md` with a complete hand-off and
stop. F07 remains deferred; do not add federation code.
