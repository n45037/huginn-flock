# PLAN.md — Huginn Flock

Status: F08 hardening and release complete; F07 federation deferred post-v1
Updated: 2026-12-08
Repository: `huginn-flock`

## 1. Vision

Build the replaceable Huginn discovery service: a public directory of self-hosted nests with signed listings, health checks, and search. A flock stores only public nest metadata. It is never in the message or media path, and anyone can run their own.

A flock must:

- Accept only signed, ownership-proven listings.
- Verify that the submitted nest URL serves the matching well-known document.
- Health-check listings without becoming an SSRF proxy.
- Search by name, description, tags, features, and API version.
- Let admins delist abusive listings and keep an audit log.
- Remain optional: direct URL and invite links always work without a flock.
- Optionally federate with other flocks later.

## 2. Non-goals

For v1:

- End-user accounts or authentication.
- Messages, channels, rooms, attachments, or media.
- Nest permissions or community data.
- GIF proxying or media caching.
- A central authority that nests must join.
- Federation between flocks (F07 is later).
- A web UI. The API and OpenAPI document are the product.

## 3. Stack and pinned versions

| Area | Choice |
|---|---|
| Language | Go 1.26+ (local toolchain 1.27.4) |
| HTTP | Fiber v3.7 |
| Database | PostgreSQL 18 Alpine |
| Driver | pgx v5 |
| Migrations | Embedded SQL, forward-only |
| Signatures | Ed25519 verification |
| IDs | ULID with type prefixes |
| Logging | `log/slog` |
| Config | TOML + environment overrides |
| Packaging | Docker image, compose with PG18 Alpine |

## 4. Architecture

```text
flock/
  cmd/flock/                 main binary
  internal/
    config/                  TOML + env config
    http/                    Fiber routes, middleware, handlers
    registry/                signed registration, ownership proof
    verify/                  well-known fetch, SSRF-safe HTTP client
    health/                  background health checker
    search/                  PostgreSQL FTS/trigram queries
    admin/                   admin auth, delist, reports
    e2e/                     end-to-end client flow tests
    federation/              peer flocks and ingestion (later)
    store/                   pgx pool, migrations, queries
  migrations/
  spec/                      pinned protocol snapshot
  SPEC_VERSION
  compose.yaml
  Dockerfile
```

Rules:

- Handlers do not contain SQL. Use store methods.
- Registry logic does not know about Fiber.
- Signature verification happens before any database write.
- Health checks run through the SSRF-safe client, never raw `http.Get`.
- Search queries are parameterized; never concatenate user input.
- Federation ingestion is opt-in and attributed; direct registrations win conflicts.
- The flock is stateless apart from PostgreSQL; no local media or message storage.

### Request flow

```text
HTTP request -> middleware (request ID, rate limit, admin auth)
             -> handler -> registry/verify -> store -> PostgreSQL
             -> response
```

## 5. Data model

- `nests` — nest_id, canonical url, name, nullable description, nullable icon_url, spec_version, public_key, api_versions, api_base_url, gateway_versions, gateway_url, features (JSONB boolean map), limits, software, tags via `nest_tags`, status (`listed`/`unreachable`/`delisted`), verified_at, last_seen_at, created_at, updated_at, consecutive_failures, last_error, next_check_at, generated `search_vector`.
- `nest_tags` — nest_id, tag.
- `registration_challenges` — id, nest_id, action, canonical url, challenge_hash, expires_at, used_at, created_at.
- `reports` — id, nest_id, reason, details, reporter_hash, status, created_at (F05).
- `admin_audit` — id, actor, action, target, metadata, created_at (F05).
- `peers` — id, url, enabled, last_sync_at, last_error (federation, later).
- `peer_listings` — peer_id, nest_id, payload, fetched_at (federation, later).

Rules:

- `nest_id` is unique. A second public key claiming the same `nest_id` is rejected.
- A URL change requires a fresh signed update and a fresh well-known verification.
- Challenges are single-use and expire quickly.
- Only public metadata is stored. No user data, messages, tokens, or private keys.
- Delisted nests are hidden from search but retained for audit and abuse handling.

## 6. Registration and ownership proof

1. A nest fetches `/.well-known/huginn-flock.json` from the flock.
2. The nest requests a challenge bound to its `nest_id`, the action, and the canonical `url`.
3. The flock issues a single-use 300-second challenge and stores only its hash.
4. The nest signs `huginn-flock-v1\n{action}\n{nest_id}\n{url}\n{challenge}\n{timestamp}` with its Ed25519 key.
5. The flock verifies the signature over the exact documented bytes, then consumes the challenge.
6. The flock fetches the nest's `/.well-known/huginn` through the SSRF-safe client and checks `nest.id`, `nest.public_url`, and `public_key` match.
7. The flock creates or replaces the listing snapshot. Registration failures create no record; update failures leave the previous listing unchanged.
8. Updates and deletes use the same signed challenge flow. Key rotation happens in place; a URL change requires the current listing key.

Conflicts:

- Same `nest_id`, different public key: reject.
- Same URL, different `nest_id`: reject until the previous listing is delisted or expires.
- Duplicate submission: idempotent update, no duplicate row.

## 7. Health checking

- Worker pool with a ticker and per-nest schedule.
- Fetch the nest well-known through the SSRF-safe client with timeout, size cap, and backoff.
- Status transitions: `listed` → `unreachable` after three consecutive failures; one success returns it to `listed`. `delisted` is never changed by a health check.
- Track `last_seen_at`, `verified_at`, consecutive failures, and last error.
- Metrics for checks, failures, latency, and queue depth.
- Admin trigger for an immediate re-check.
- A failed check never deletes a listing automatically; it only changes status.

## 8. Search

- PostgreSQL full-text search (`simple` configuration, generated weighted
  `search_vector`) plus trigram indexes for escaped substring matches on names
  and descriptions.
- Filters: `q`, repeatable `tag` and `feature`, and `api_version`; public
  results include `listed` and `unreachable` and exclude `delisted` in SQL.
- Keyset pagination with opaque, filter-bound, 24-hour cursors and stable
  ordering; the protocol page envelope has no total count.
- Ordering is the protocol order: name ascending, `last_seen` and `created`
  newest first, `nest_id` ascending as the tie-breaker. `q` filters but does not
  rank; a relevance sort would be a protocol change.
- Empty states return `{items: [], page: {next: null, prev: null, has_more:
  false}}`, and a development seed script provides sample listings.
- Tests for relevance (FTS and substring), SQL injection, filters, visibility,
  and pagination.

## 9. Federation (later)

Status: blocked on the protocol. v1 explicitly advertises
`features.federation: false` and defines no peer, attribution, freshness, or
conflict schema. See `plans/07-federation.md`.

- Opt-in peer table; a flock can pull public listings from another flock.
- Dedupe by `nest_id`; direct registrations win over peer copies.
- Attribute the source flock and track freshness.
- Admin controls to disable a peer or purge its listings.
- Federation never proxies messages, media, or user data.

## 10. Security model

- Treat every registration, URL, name, description, and report as untrusted.
- Verify Ed25519 signatures over the exact documented bytes before writes.
- Prevent replay with single-use, expiring challenges.
- SSRF protection: HTTPS only; resolve DNS; reject loopback, private, link-local, multicast, and metadata addresses; cap redirects, response size, and time.
- Rate-limit registration, updates, reports, and search.
- Hash admin tokens and compare in constant time.
- Do not log tokens, signatures, or full request bodies.
- Do not expose a default admin credential.
- Back up PostgreSQL before destructive migrations.
- Store only public nest metadata.

## 11. Milestones

| Milestone | Outcome |
|---|---|
| M0 Foundations | F01: Fiber app, PostgreSQL, health, Docker, CI |
| M1 Registry | F02: RC snapshot, signed registration, ownership proof |
| M2 Discovery | F03–F04: health checker and search |
| M3 Operations | F05–F06: admin/moderation and client integration |
| M4 Federation | F07: optional peer ingestion (blocked on protocol) |
| M5 Release | F08: hardening, backup, load test, release (complete; tag pending) |

## 12. Chunk index

| Chunk | Status | File |
|---|---|---|
| F01 Foundation | complete | `plans/01-foundation.md` |
| F02 Registry | complete | `plans/02-registry.md` |
| F03 Health checker | complete | `plans/03-health.md` |
| F04 Search | complete | `plans/04-search.md` |
| F05 Admin and moderation | complete | `plans/05-admin-moderation.md` |
| F06 Client integration | complete | `plans/06-client-integration.md` |
| F07 Federation | blocked on protocol | `plans/07-federation.md` |
| F08 Hardening and release | complete | `plans/08-hardening-release.md` |

Each chunk has 3–5 tasks and must fit in one session. See `AGENTS.md` for the stop rule.

## 13. Cross-repo contracts

- `huginn-protocol` — normative OpenAPI, AsyncAPI, JSON Schema, and fixtures.
- `huginn-nest` — registers itself with a signed listing and serves the matching well-known document.
- `huginn-client` — searches one or more flocks and can always connect directly without one.
- This repo — registry, health, search, moderation, optional federation.

Rules:

- Protocol changes start in `huginn-protocol`, then land here, then in nest/client.
- Do not change wire behavior in a flock-only session.
- The flock must remain replaceable: multiple flocks, direct URL, and invites always work.
- Nest listings are opt-in and signed by the nest keypair.

## 14. Risks

| Risk | Mitigation |
|---|---|
| SSRF through registration or health checks | Central SSRF-safe client, DNS/IP checks, redirect and size caps, tests |
| Signature replay | Single-use expiring challenges, canonical byte encoding, timestamp window |
| Directory centralization | Multi-flock client support, direct URL/invite fallback, federation optional |
| PostgreSQL operational burden | Docker compose, migrations, backup docs, health checks |
| Federation spam or poisoning | Opt-in peers, attribution, dedupe by nest_id, direct registration wins |
| Search relevance or injection | FTS + trigram, parameterized queries, ranking tests |
| Health false positives | Status transitions, failure counts, no automatic deletion |
| Abuse reports | Rate limits, admin audit, delist/relist workflow |

## 15. Decisions and ADRs

ADRs in `docs/adr/`:

- ADR-0001: PostgreSQL 18 and the pgx/migration boundary.
- ADR-0002: Signed registration and canonical payload bytes.
- ADR-0003: SSRF policy and the safe well-known client.
- ADR-0004: Health scheduling, leasing, transitions, and backoff.
- ADR-0005: Search indexing, keyset pagination, and cursor binding.
- ADR-0006: Admin authentication, audit, report privacy, and rate limits.

Still to write with their chunks: federation conflict rules.

## 16. Current state

- F01 foundation is complete: Fiber app, PostgreSQL 18, migrations, meta endpoints, Docker, CI, and docs.
- F02 registry is complete: the `1.0.0-rc.1` snapshot is vendored, the RC
  well-known document and error envelope are live, canonical URLs and the
  SSRF-safe client are implemented, and signed challenge/register/update/delete
  work against PostgreSQL.
- F03 health checking is complete: `next_check_at` scheduling with leased
  claims, a configurable worker pool, SSRF-safe re-verification, three-failure
  transition to `unreachable`, one-success recovery, exponential backoff,
  in-process metrics, and a `CheckNow` seam for F05 admin relisting.
- F04 search is complete: generated FTS plus trigram/filter/sort indexes,
  parameterized filters, keyset pages with filter-bound 24-hour cursors, public
  list and detail endpoints, empty-state handling, and a development seed
  script.
- F05 admin and moderation is complete: hashed operator tokens with constant-time
  comparison, read-only/full capabilities and audit, an internal audit trail,
  public abuse reports with salted reporter hashes and a 24-hour window,
  delist/relist with asynchronous health checks, admin listing/report queues,
  and per-source rate limits with `429 rate_limited`.
- F06 client integration is complete: a published client API guide and examples,
  a documented no-CORS decision, `no-store` health endpoints, a real
  register → search → detail integration test against PostgreSQL and a fake
  SSRF-safe nest, and an operational flock/nest/client compatibility matrix.
- F07 federation is **deferred post-v1**: v1 explicitly advertises
  `features.federation: false`, defines no peer/attribution/freshness schema,
  and says cross-flock federation requires an additive field or a new major
  version. `plans/07-federation.md` records the required protocol work.
- F08 hardening and release is complete: private Prometheus metrics with
  request/health instrumentation, migration checksums, backup/restore scripts,
  benchmark and query-plan documentation, security headers, explicit trusted
  proxy support, protocol rate-limit headers, OCI labels, a Docker healthcheck,
  and a `make release-check` gate. F07 is intentionally out of scope.
- Git repository is initialized with `origin` at
  `github.com:n45037/huginn-flock`; `main` tracks `origin/main`.
- `spec/` is the full `huginn-protocol` `1.0.0-rc.1` snapshot; `SPEC_VERSION` is
  `1.0.0-rc.1`.
- `plans/01-foundation.md` through `plans/06-client-integration.md` and
  `plans/08-hardening-release.md` are materialized and complete.
- Next: a human release review, then tag `flock-v0.1.0` and publish the image
  using `docs/release.md`. F07 stays post-v1 until the protocol defines
  federation.
