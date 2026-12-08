# F03 — Health checker

Status: in progress
Goal: continuously re-verify every listed nest through the SSRF-safe client,
track failures and observation timestamps, move listings between `listed` and
`unreachable` with the protocol threshold and backoff, and expose enough
internal metrics and a check-now seam for later admin moderation.
Prerequisites: F02 complete. `make check` green. PostgreSQL 18 reachable.
Read first: `AGENTS.md`, `docs/PLAN.md`, `docs/PROGRESS.md`,
`spec/docs/flock.md` sections 6 and 7, `docs/architecture.md`,
`docs/security.md`, this file.

## Tasks (5 max)

- [x] **Task 1 — Health schedule schema and store.** Add a forward-only
  `0003_health` migration with `next_check_at` and a due index, then add store
  methods to claim due listings with `FOR UPDATE SKIP LOCKED` and a lease,
  record a successful check (refresh `verified_at`/`last_seen_at`, clear
  failures, restore `listed`, schedule the next check), record a failure
  (increment the counter, store a bounded error, move to `unreachable` at the
  threshold, back off the next check), and trigger an immediate re-check.
  Health updates must never change a `delisted` record. Add PostgreSQL
  integration tests for claiming, leases, threshold transitions, recovery, and
  delisted immutability.

- [x] **Task 2 — Health checker service.** Add `internal/health` with a ticker,
  a bounded worker pool, and an exported one-cycle entry point for tests. Each
  check calls `verify.Verify` with the stored nest ID, URL, and public key —
  never raw HTTP. Implement exponential backoff for unreachable nests, the
  configured failure threshold, in-process counters for checks, successes,
  failures, status transitions, latency, and claimed queue depth, and a
  `CheckNow` method that later admin relisting can call. Unit tests use fake
  stores and verifiers to cover flaky, offline, recovered, and decommissioned
  nests.

- [ ] **Task 3 — Configuration and lifecycle.** Add `health_check_workers`
  (default 4) and `health_failure_threshold` (default 3, protocol default)
  configuration with validation, environment overrides, TOML and `.env.example`
  entries, and compose passthrough. Start and stop the checker with the server
  context so shutdown drains it before the database pool closes. Keep the
  advertised `limits.health_check_interval_ms` equal to the configured base
  interval.

- [ ] **Task 4 — Tests and operator documentation.** Extend integration tests
  to cover the real store/service path, run `go test -race ./...` and the
  PostgreSQL integration suite, and update `docs/architecture.md`,
  `docs/security.md`, `docs/deployment.md`, and `README.md` with health-check
  behavior, status transitions, backoff, metrics, and operations. Record the
  scheduling decision in an ADR.

- [ ] **Task 5 — Verification and hand-off.** Run `make check`, the PostgreSQL
  integration suite, and the protocol contract check; review the final diff;
  update `docs/PLAN.md`, this file, and `docs/PROGRESS.md` with a complete
  hand-off. Commit each task with a conventional message.

## Design notes

- Health scheduling lives in PostgreSQL (`next_check_at`), not in process
  memory, so a restart or a second replica resumes where the first stopped.
- Claiming uses a lease: the claim moves `next_check_at` forward before the
  fetch starts. A crashed worker loses the lease and the record becomes due
  again; a healthy worker records the real next interval when it finishes.
- `delisted` records are never claimed, and every health write preserves
  `delisted` even if an admin delists a record while a check is in flight.
- The base interval is the advertised 300-second default (configurable).
  Failures back off exponentially (2x, 4x, then 8x capped), while one success
  returns to the base interval.
- Metrics are in-process counters logged per cycle. A public metrics endpoint
  is F08 observability work; F03 must not add protocol surface.
- The HTTP admin trigger lands in F05. F03 exposes `CheckNow` and the store
  trigger as the seam, not a route.

## Acceptance criteria

- `next_check_at` exists with an index supporting due selection; existing rows
  become due immediately.
- Two concurrent claimers never return the same due listing; claimed records
  stay leased until the check records a result.
- Every check goes through `internal/verify` with the stored nest ID, canonical
  URL, and public key.
- Three consecutive failures move `listed` to `unreachable`; one success moves
  `unreachable` back to `listed` and refreshes `verified_at` and
  `last_seen_at`; failures never delete a listing.
- `delisted` is never changed by a check, a trigger, or a race.
- Failed checks store a bounded `last_error`, reset on success, and schedule
  exponential backoff; successful checks schedule the base interval.
- The checker starts with `serve`, uses the configured worker count, and exits
  cleanly on shutdown before the database pool closes.
- `/.well-known/huginn-flock.json` advertises the actual base interval.
- `make check`, `go test -race ./...`, the PostgreSQL integration suite, and
  the contract check pass.
- `docs/PROGRESS.md` contains a complete hand-off; every source file has the
  AGPL header.

## Verification

- `make check`
- `TEST_DATABASE_URL='postgres://flock:flock-dev-only@localhost:5432/flock?sslmode=disable' make test-integration`
- `go test -race ./...`
- `node ../protocol/scripts/contract-check.mjs --spec spec`
- `curl -fsS localhost:8081/.well-known/huginn-flock.json`
- `git diff --check`

## Stop rule

Do not start F04. Update `docs/PROGRESS.md` with a complete hand-off and stop.
