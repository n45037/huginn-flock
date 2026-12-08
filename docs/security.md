# Security — Huginn Flock

The flock handles only public nest metadata, but every registration, URL,
name, description, and report is untrusted input. This document records the
security invariants; later chunks add the controls they describe.

## Threat model

- An attacker registers a listing that points at internal infrastructure
  (SSRF), impersonates another nest, or poisons search results.
- An attacker replays a captured registration/update/delete payload.
- An attacker tries to hijack an existing listing by changing its URL or key.
- An attacker floods registration, reports, or search.
- An operator leaks secrets through config, logs, or committed files.
- A compromised peer flock injects listings through federation.

Non-goals: protecting message content, end-user accounts, or nest private data
— the flock never stores or proxies them.

## Registrations and ownership

- Verify Ed25519 signatures over the exact documented canonical bytes before
  any listing write.
- Bind challenges to one action, nest ID, and canonical URL; store only a
  SHA-256 hash and consume the challenge after the signature verifies.
- Reject a non-canonical URL instead of rewriting it. The signature covers the
  submitted bytes.
- Fetch `{url}/.well-known/huginn` and compare `nest.id`, `nest.public_url`,
  and `public_key` with the signed action.
- Registration conflicts when the nest ID or an active URL already exists,
  including a delisted record for the same nest ID.
- Key rotation happens in place: the new key must be served from the existing
  URL and sign the update. Changing the URL requires the current listing key,
  so a document that reuses a victim's nest ID cannot move the listing. A URL
  and key cannot change in one action.
- Delete has no well-known fetch. The signed `public_key` must equal the stored
  listing key, and a delisted record cannot be owner-deleted.
- A delisted record is hidden from public list/detail, cannot be
  re-registered, and only an admin may relist it.

## SSRF policy for outbound fetches

All nest well-known fetches and health checks use one central safe client:

- HTTPS only; plain HTTP only for loopback hosts with the explicit
  development-only `allow_loopback_http` flag.
- Resolve DNS and reject loopback, private, link-local, multicast, unspecified,
  documentation, benchmark, shared, transition, and cloud metadata addresses,
  including IPv4-mapped IPv6.
- Dial a validated address rather than the hostname, and re-check every
  redirect to prevent DNS rebinding.
- Follow at most two redirects; reject any redirect to a non-public address or
  a disallowed scheme.
- Cap the total fetch at 5 seconds and the body at 64 KiB.
- Require a JSON content type and never download icons, embeds, attachments, or
  any resource other than the well-known document.
- Disable proxies and cookies; never forward client headers.
- Never return raw fetch errors or bodies to untrusted callers.

## Health checks

- Every check repeats the registration well-known fetch through the central
  SSRF-safe client; health code never opens a raw HTTP connection.
- Checks are claimed from PostgreSQL with a lease. Anonymous callers cannot
  trigger a fetch; the only immediate-trigger seam is the authenticated admin
  relist flow.
- A failed check stores a bounded error and increments a counter; it never
  deletes a listing. Three consecutive failures move `listed` to `unreachable`;
  one success restores `listed`.
- Status writes preserve `delisted` even when an admin delists a record while a
  check is in flight. Delisted records are never claimed.
- Failure delays back off exponentially to avoid hammering an offline nest.
  The advertised interval is the base interval, not a retry guarantee.

## Public search

- Every filter value is validated and passed as a query parameter; no user
  input is concatenated into SQL. Substring patterns escape `%`, `_`, and the
  escape character, and `q` never reaches an FTS query parser as operator
  syntax.
- `q` is trimmed and limited to 200 characters; tags, features, API versions,
  sort, limit, and cursor are bounded before any query runs. Invalid UTF-8, NUL
  bytes, duplicate scalar parameters, and unknown sort values are rejected.
- Public list and detail queries filter `status <> 'delisted'` in SQL. Unknown
  and delisted detail IDs return the same `404 not_found`, so the API does not
  reveal hidden records.
- Cursors are opaque and bound to the endpoint, sort, exact filter set, and an
  expiry. A malformed, expired, or mismatched cursor returns
  `400 invalid_cursor` and does not reach the store. A cursor contains only
  public sort keys and a public nest ID.
- Search never returns full-text parse errors, SQL errors, or database details
  to callers; they are logged with the request ID and mapped to `500 internal`.

## Replay and input handling

- Challenges are 32 random bytes, single-use, expiring after 300 seconds, and
  hashed at rest.
- Enforce a 300-second window on the signed timestamp.
- Bound live challenges per nest.
- Validate URL scheme, host, length, tags, versions, limits, features, and text
  fields before writes.
- Search queries are parameterized; user input is never concatenated into SQL.
- Responses ignore unknown optional fields where safe; API v1 is
  additive-only.
- Request bodies are limited to 64 KiB for the JSON API.

## Admin and moderation

- Admin tokens are configured out of band, hashed with SHA-256 at startup, and
  stored only as digests in `admin_tokens`. No default admin credential exists;
  an empty token set disables every admin route.
- Presented tokens are compared against all active digests with
  `crypto/subtle.ConstantTimeCompare` and no early exit. Missing or invalid
  tokens return `401 unauthorized`; valid tokens without the required
  capability return `403 forbidden`.
- Full `admin` and narrower `read_only` capabilities are supported, and every
  admin route checks its own requirement.
- Every admin response, including `401`, `403`, and `429`, carries
  `Cache-Control: no-store`. Admin requests are rate-limited before
  authentication, so failed bearer guesses are bounded too.
- Delist, relist, and report-status changes write exactly one `admin_audit` row
  in the same transaction as the change. Audit rows contain the token ID, never
  the token or its digest.
- Delisted nests are hidden from public list/detail immediately, cannot
  re-register or owner-delete, and are never health-checked. Relist resets the
  failure state and schedules an asynchronous health check; it never performs a
  blocking fetch in the admin request.
- A relist whose URL is now owned by another active listing returns
  `409 conflict`; no state or audit row is changed.
- Reports are retained when a listing is delisted or deleted. `reports` has no
  foreign key to `nests` on purpose.
- Report `reason` is a bounded lowercase snake_case token; unknown v1 values are
  accepted. `details` is optional, bounded to 2000 characters, stored as
  untrusted text, and never rendered or logged.
- The reporter's source address is HMAC-SHA256 hashed with a configured salt.
  The raw address and hash are never returned by the API or written to logs.
  The one-open-report-per-source-and-listing 24-hour window returns
  `429 rate_limited`.
- Admin list cursors are opaque, filter-bound, and expire after 24 hours. They
  contain only listing/report keys the admin could already see.

## Rate limiting

- Registration (`challenges`, register, update, delete), public search/detail,
  public report creation, and admin requests are rate-limited per source.
- Report creation also has a per-source-and-listing bucket, in addition to the
  database-enforced 24-hour duplicate window.
- Limits are in-memory fixed windows: per process, reset on restart, and bounded
  in tracked keys. Over-limit requests return `429 rate_limited` with a
  `Retry-After` header and a `retry_after` detail. Limited routes also send
  `X-RateLimit-Limit`, `X-RateLimit-Remaining`, and `X-RateLimit-Reset` (Unix
  epoch seconds).
- The existing per-nest live-challenge cap remains. Health checks are never
  triggered ad hoc by anonymous callers and are scheduled from a database lease
  with a bounded worker pool and exponential failure backoff.
- Behind a reverse proxy, source keys are the direct peer unless
  `trust_proxy` is enabled with an explicit `trusted_proxies` IP/CIDR allowlist.
  Only requests from those peers may supply `X-Forwarded-For`; all other
  forwarding headers are ignored. The default is no trust, so a spoofed header
  cannot bypass source limits.
- Security headers on every response: `X-Content-Type-Options: nosniff`,
  `X-Frame-Options: DENY`, `Referrer-Policy: no-referrer`, and a JSON-safe
  `Content-Security-Policy`.
- Metrics are disabled by default and served only on the separate
  `metrics_address` listener. Keep it on a private interface; never proxy it
  through the public hostname.

## Secrets and logging

- Never commit tokens, database dumps, `.env`, `flock.toml`, or private keys.
- The database URL is read from the environment or a secret manager and is
  never logged, including on connection failure.
- Logs never include tokens, signatures, challenge values, full request bodies,
  reporter addresses, report details, or query strings.
- Request logs include request ID, method, path, status, duration, and IP; the
  request ID is returned to clients for correlation.
- Admin token plaintext lives only in operator configuration; PostgreSQL stores
  only SHA-256 digests. Report reporter hashes use HMAC-SHA256 with a configured
  salt and are never serialized by the API.
- `report_hash_salt` is required in production; in development the process
  generates an ephemeral salt when it is unset and logs a warning.

## Transport and deployment

- Terminate TLS at a reverse proxy; the public surface is HTTPS only.
- Set `FLOCK_PUBLIC_URL` to the canonical HTTPS URL in production.
- Never enable `FLOCK_ALLOW_LOOPBACK_HTTP` in production; config validation
  rejects it when `FLOCK_ENV=production`.
- Restrict PostgreSQL and admin routes to private networks.
- Run the container as a non-root user (the image does).
- Back up before destructive migrations; encrypt and expire dumps.
- Keep dependencies pinned and review advisories; run `make check` in CI.

## Reporting a vulnerability

Do not open a public issue for an exploitable finding. Contact the maintainers
privately with reproduction steps, affected version/commit, and impact. Do not
include real user data, production tokens, or database dumps.
