# PLAN.md — Huginn Flock

Status: F01 foundation complete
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

- `nests` — nest_id, url, name, description, icon_url, public_key, api_versions, gateway_versions, features, member_count, last_seen, status, created_at, updated_at.
- `nest_tags` — nest_id, tag.
- `registration_challenges` — id, nest_id, challenge_hash, expires_at, used_at.
- `reports` — id, nest_id, reason, details, reporter_hash, status, created_at.
- `admin_audit` — id, actor, action, target, metadata, created_at.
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
2. The nest requests a challenge for its `nest_id` and public key.
3. The flock issues a single-use challenge with a short expiry.
4. The nest signs a canonical payload containing `nest_id`, `url`, metadata, versions, features, tags, the challenge, and a timestamp.
5. The flock verifies the signature over the exact documented bytes.
6. The flock fetches the nest's `/.well-known/huginn-nest.json` through the SSRF-safe client and checks `nest_id`, public key, and URL match.
7. The flock upserts the listing.
8. Updates and deletes use the same signed challenge flow.

Conflicts:

- Same `nest_id`, different public key: reject.
- Same URL, different `nest_id`: reject until the previous listing is delisted or expires.
- Duplicate submission: idempotent update, no duplicate row.

## 7. Health checking

- Worker pool with a ticker and per-nest schedule.
- Fetch the nest well-known with timeout, size cap, and backoff.
- Status transitions: `unknown` → `online` → `degraded` → `offline`.
- Track `last_seen`, consecutive failures, and last error.
- Metrics for checks, failures, latency, and queue depth.
- Admin trigger for an immediate re-check.
- A failed check never deletes a listing automatically; it only changes status.

## 8. Search

- PostgreSQL full-text search plus trigram indexes for names and descriptions.
- Filters: `q`, `tag`, `feature`, `api_version`, `status`.
- Cursor pagination, stable ordering, and total counts where cheap.
- Ranking: exact name match, prefix, FTS rank, health, member count, freshness.
- Empty states and a seed script with sample nests.
- Tests for relevance, SQL injection, and pagination.

## 9. Federation (later)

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
| M1 Registry | F02: signed registration and ownership proof |
| M2 Discovery | F03–F04: health checker and search |
| M3 Operations | F05–F06: admin/moderation and client integration |
| M4 Federation | F07: optional peer ingestion |
| M5 Release | F08: hardening, backup, load test, release |

## 12. Chunk index

| Chunk | Status | File |
|---|---|---|
| F01 Foundation | complete | `plans/01-foundation.md` |
| F02 Registry | not started | `plans/02-registry.md` (not materialized) |
| F03 Health checker | not started | `plans/03-health.md` (not materialized) |
| F04 Search | not started | `plans/04-search.md` (not materialized) |
| F05 Admin and moderation | not started | `plans/05-admin-moderation.md` (not materialized) |
| F06 Client integration | not started | `plans/06-client-integration.md` (not materialized) |
| F07 Federation | not started | `plans/07-federation.md` (not materialized) |
| F08 Hardening and release | not started | `plans/08-hardening-release.md` (not materialized) |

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

Create ADRs in `docs/adr/` for:

- PostgreSQL 18 and the pgx/migration boundary.
- Signed registration and canonical payload encoding.
- SSRF policy and the safe HTTP client.
- Health-check schedule, backoff, and status model.
- Search ranking and indexing.
- Federation rules and conflict resolution.
- Admin authentication and audit logging.

## 16. Current state

- F01 foundation is complete: Fiber app, PostgreSQL 18, migrations, meta endpoints, Docker, CI, and docs.
- Git repository is initialized with local commits; no remote yet.
- `spec/` is a placeholder and `SPEC_VERSION` is `unreleased`; the protocol snapshot lands when `huginn-protocol` P01 publishes one.
- Only `plans/01-foundation.md` is materialized.
- Start at F02: materialize `plans/02-registry.md` before coding.
