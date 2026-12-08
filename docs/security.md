# Security — Huginn Flock

The flock handles only public nest metadata, but every registration, URL,
name, description, and report is untrusted input. This document records the
security invariants; later chunks add the controls they describe.

## Threat model

- An attacker registers a listing that points at internal infrastructure
  (SSRF), impersonates another nest, or poisons search results.
- An attacker replays a captured registration/update/delete payload.
- An attacker floods registration, reports, or search.
- An operator leaks secrets through config, logs, or committed files.
- A compromised peer flock injects listings through federation.

Non-goals: protecting message content, end-user accounts, or nest private data
— the flock never stores or proxies them.

## Registrations and ownership

- Verify Ed25519 signatures over the exact documented canonical bytes before
  any database write.
- Bind challenges to a single use and a short expiry; store only a hash.
- Fetch the nest's well-known document to prove control of the URL and compare
  `nest_id`, public key, and URL.
- Reject a second public key for an existing `nest_id`.
- URL changes require a fresh signed update and a fresh well-known check.
- Reject conflicts where a URL is already owned by another `nest_id`.

## SSRF policy for outbound fetches

All nest well-known fetches and health checks use one central safe client:

- HTTPS only; no plain HTTP.
- Resolve DNS and reject loopback, private, link-local, multicast, unspecified,
  and cloud metadata addresses (IPv4 and IPv6).
- Re-check the resolved address at dial time to prevent DNS rebinding.
- Do not follow redirects to private ranges; cap redirect count.
- Cap response size, connection time, and total time.
- Never return raw fetch errors or bodies to untrusted callers.
- Never proxy media, GIF provider traffic, or arbitrary user URLs.

## Replay and input handling

- Challenges are single-use, expiring, and hashed at rest.
- Enforce a bounded timestamp window on signed payloads.
- Validate URL scheme, host, length, tags, and text fields before writes.
- Search queries are parameterized; user input is never concatenated into SQL.
- Responses ignore unknown optional fields where safe; API v1 is
  additive-only.

## Admin and moderation (F05)

- Admin tokens are hashed at rest and compared in constant time.
- No default admin credential is shipped; an unset token disables admin routes.
- Delist, relist, and report actions are written to `admin_audit`.
- Delisted nests are hidden from search but retained for abuse handling.
- Rate-limit admin authentication attempts and log failures without tokens.

## Rate limiting

Registration, updates, reports, admin auth, and search are rate-limited. Limits
are applied per source and per nest key where appropriate, with documented
`429` responses. Health checks are scheduled and capped, never triggered ad hoc
by anonymous callers.

## Secrets and logging

- Never commit tokens, database dumps, `.env`, `flock.toml`, or private keys.
- The database URL is read from the environment or a secret manager and is
  never logged, including on connection failure.
- Logs never include tokens, signatures, full request bodies, or query strings.
- Request logs include request ID, method, path, status, duration, and IP; the
  request ID is returned to clients for correlation.
- Admin tokens, if configured, live only in hashed form.

## Transport and deployment

- Terminate TLS at a reverse proxy; the public surface is HTTPS only.
- Restrict PostgreSQL and admin routes to private networks.
- Run the container as a non-root user (the image does).
- Back up before destructive migrations; encrypt and expire dumps.
- Keep dependencies pinned and review advisories; run `make check` in CI.

## Reporting a vulnerability

Do not open a public issue for an exploitable finding. Contact the maintainers
privately with reproduction steps, affected version/commit, and impact. Do not
include real user data, production tokens, or database dumps.
