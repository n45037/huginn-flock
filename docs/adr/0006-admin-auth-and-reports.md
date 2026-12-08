# ADR 0006 — Admin authentication, audit, and report privacy

Status: accepted
Date: 2026-12-08
Supersedes: none

## Context

The flock is a public directory, so anyone can file an abuse report and any
operator must be able to hide a listing quickly. v1 defines operator-issued
bearer tokens, `401 unauthorized` for missing or invalid tokens, `403 forbidden`
for insufficient capability, an internal audit trail, and a public report
endpoint that never exposes reporter identity. Reports must survive listing
deletion, and admin responses must never be cached by shared caches.

The protocol leaves token storage, capability granularity, report retention, and
rate-limit mechanics to the implementation, as long as a full admin capability
exists and every endpoint checks its own requirement.

## Decision

- **Token storage.** `admin_tokens` stores a SHA-256 digest, label,
  capabilities, creation time, and revocation time. Plaintext tokens exist only
  in operator configuration (a TOML `[[admin_tokens]]` entry or the single
  `FLOCK_ADMIN_TOKEN` environment variable). No default token is shipped; an
  empty configured set disables the admin API.
- **Provisioning.** On startup the process hashes the configured tokens, upserts
  them by digest, and revokes active tokens that disappeared from configuration.
  Removing a token from configuration and restarting is therefore a real
  revocation. Re-adding the same token reactivates the existing row and ID.
- **Comparison.** Authentication hashes the presented bearer once and compares
  it against every active digest with `crypto/subtle.ConstantTimeCompare`. The
  loop does not stop at the first match. Stored digests are fixed 32-byte
  values.
- **Capabilities.** `admin` permits reads and mutations; `read_only` permits the
  admin list endpoints only. Every route declares `read` or `admin`, so a valid
  but narrower token receives `403 forbidden`. Configuration requires at least
  one full admin token whenever tokens are configured.
- **Audit.** `admin_audit` records the token ID (never the token or digest),
  action, target, JSON metadata, and time. Delist/relist and report updates
  insert the audit row in the same transaction as the change, so an audit
  failure rolls the action back. v1 exposes no audit endpoint.
- **Reports.** `reports` has no foreign key to `nests`, so owner deletion leaves
  moderation history intact. `reason` accepts any lowercase snake_case token of
  1–64 characters, not only the known v1 values. `details` is optional, bounded
  to 2000 characters, stored as untrusted text, and never rendered. The reporter
  address is HMAC-SHA256 hashed with a configured salt; the raw address and hash
  are never returned or logged.
- **Report windows.** A second open report from the same source and listing
  inside 24 hours returns `429 rate_limited`. A report older than the window
  does not block a new one. Reports are retained indefinitely for now, which the
  protocol permits; a purge policy is future work.
- **Moderation.** Delist sets `status = 'delisted'` immediately, which excludes
  the record from public SQL. Relist sets `status = 'listed'`, clears failure
  state, and sets `next_check_at = now()` so the existing health worker verifies
  asynchronously. Both are idempotent. Relisting a URL now owned by another
  active listing returns `409 conflict`; the protocol does not define this case.
- **Rate limits.** A bounded in-memory fixed-window limiter covers registration,
  search/detail, report creation per source, report creation per source and
  listing, and admin requests (before authentication). Over-limit requests get
  the shared `429 rate_limited` envelope, `Retry-After`, and a `retry_after`
  detail. Health checks remain database-scheduled and are not affected.
- **Caching.** Every admin response, including `401`, `403`, and `429`, carries
  `Cache-Control: no-store`.

## Consequences

- Tokens rotate by editing configuration and restarting. There is no online
  token-creation endpoint, so a leaked token cannot be replaced without a
  deploy; revocation is still immediate on the next startup.
- Rate limits are per process, not cluster-wide. Multiple replicas each allow
  the configured rate, and restarts reset windows. PostgreSQL remains the only
  durable store. A shared limiter is future hardening work.
- Behind a reverse proxy, the source key is the proxy address unless proxy
  header trust is configured; deployments must account for that when tuning
  limits. Trusting `X-Forwarded-For` blindly would be worse.
- Report rows grow without bound. Indefinite retention preserves moderation
  history and is protocol-compliant, but a purge job should arrive with
  federation or release hardening.
- The relist URL-conflict `409` is a flock-side decision. If the protocol later
  defines conflict resolution, this behavior must move to the protocol first.
- Audit rows are not exposed, so operators inspect them with SQL. The schema
  keeps the fields a future additive audit endpoint would need.

## References

- [Protocol: reports](../../spec/docs/flock.md#9-reports)
- [Protocol: admin moderation](../../spec/docs/flock.md#10-admin-moderation)
- [Protocol: failure handling and rate limits](../../spec/docs/flock.md#12-failure-handling-and-rate-limits)
- [Admin update schema](../../spec/schemas/flock/admin-listing-update-request.yaml)
- [Report schema](../../spec/schemas/flock/report.yaml)
