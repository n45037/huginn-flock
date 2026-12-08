# ADR-0004: Health scheduling, status transitions, and backoff

Status: accepted
Date: 2026-12-08

## Context

Every listed nest must be re-verified periodically through the SSRF-safe
well-known client. The flock may restart, run more than one replica, host
thousands of listings, and must not hammer an offline nest. A health check must
never delete a listing, never resurrect a delisted record, and must not become
an anonymous-triggered fetch primitive.

The protocol requires three consecutive failures before `listed` becomes
`unreachable` and one success to restore `listed`; the threshold may be
configurable but the default is part of v1 behavior. The advertised
`limits.health_check_interval_ms` is the base interval, not a per-record retry
delay.

## Decision

- The schedule lives in PostgreSQL as `nests.next_check_at`, indexed for
  non-delisted records. Existing listings become due immediately when the
  `0003_health` migration is applied.
- A cycle claims due records with `FOR UPDATE SKIP LOCKED` and moves
  `next_check_at` forward by a short lease before fetching. Concurrent workers
  and replicas never claim the same record; a crashed worker's lease expires
  and the record becomes due again.
- Every check calls `internal/verify.Verify` with the stored nest ID, canonical
  URL, and public key. Health code never opens a raw HTTP client.
- A successful check sets `listed`, refreshes `verified_at` and `last_seen_at`,
  clears `consecutive_failures` and `last_error`, and schedules the base
  interval. An `unreachable` record is restored by one success.
- A failed check increments `consecutive_failures`, stores the error truncated
  to 500 characters, and moves a non-delisted record to `unreachable` once the
  threshold is reached. Both the increment and the transition happen in one
  SQL statement so concurrent delisting cannot be overwritten: the case
  expression always preserves `delisted`.
- Failure delays are exponential: `2x`, `4x`, then `8x` the base interval,
  capped at 24 hours and never shorter than the base interval. One success
  returns to the base interval.
- The checker polls every 30 seconds (or the base interval when shorter) and
  drains full batches immediately, so a backlog is not limited to one batch per
  base interval.
- Metrics are process-local counters for cycles, checks, successes, failures,
  transitions, latency, and claimed queue depth, logged as structured summaries.
  A metrics endpoint is F08 observability work, not protocol surface.
- The admin check-now trigger is a service/store seam (`CheckNow`,
  `TriggerNestCheck`) in F03. The authenticated admin route lands in F05.

## Consequences

- Health checks are at-least-once: a crash after a successful fetch but before
  the result is recorded causes another check after the lease, which is safe
  because checks are read-only against the nest.
- The base interval is what the well-known document advertises. Operators
  should not infer that every record is checked exactly on that period after
  failures.
- A listing whose key rotated without a signed update fails identity checks and
  becomes unreachable; the owner must submit a signed update to restore it.
- Public visibility stays protocol-defined: `listed` and `unreachable` are
  visible with status, `delisted` is hidden and never changed by a check.
- Tuning worker count and threshold is configuration, not code. The default
  threshold remains 3.
