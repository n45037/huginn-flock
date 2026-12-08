# F04 — Search

Status: in progress
Goal: make the public directory usable. Add PostgreSQL full-text and trigram
indexes, a parameterized search store, opaque filter-bound cursors, and the
public `GET /api/v1/nests` list and `GET /api/v1/nests/{nest_id}` detail
endpoints from `spec/docs/flock.md` section 8. Delisted records stay hidden;
`listed` and `unreachable` records are public with their status.
Prerequisites: F03 complete. `make check` green. PostgreSQL 18 reachable.
Read first: `AGENTS.md`, `docs/PLAN.md`, `docs/PROGRESS.md`,
`spec/docs/flock.md` sections 7 and 8, `spec/docs/conventions.md` section 4,
`spec/schemas/flock/listing.yaml`, `spec/schemas/flock/listing-list-response.yaml`,
`spec/schemas/common/page.yaml`, `docs/architecture.md`, `docs/security.md`,
this file.

## Tasks (5 max)

- [x] **Task 1 — Search schema and store queries.** Add a forward-only
  `0004_search` migration: the `pg_trgm` extension, a generated `search_vector`
  (name weight A, description weight B) with a GIN index, trigram GIN indexes on
  name and description, GIN indexes on `features` and `api_versions`, a
  `(tag, nest_id)` index on `nest_tags`, and partial sort indexes for
  `lower(name)`, `last_seen_at DESC`, and `created_at DESC`. Add store methods
  `SearchNests` (text, repeated tag AND, repeated feature AND, API version,
  keyset cursor, delisted exclusion, `limit + 1` probe, batched tag hydration)
  and `GetPublicNest` (404 for unknown or delisted). Add PostgreSQL integration
  tests for filters, visibility, ordering, keyset walks, and SQL injection.

- [x] **Task 2 — Search service and opaque cursors.** Add `internal/search`
  with `Params`, `Sort`, `Page`, and a store-backed `Service`. Cursors are
  base64url JSON, bound to the endpoint, sort, and exact filter set through a
  SHA-256 fingerprint, carry the last item's sort key and `nest_id`, and expire
  after 24 hours. Reject malformed, expired, or mismatched cursors with
  `ErrInvalidCursor`. Unit tests cover cursor round-trips, mismatches, expiry,
  malformed input, invalid parameters, and page construction from the
  `limit + 1` probe.

- [x] **Task 3 — Public list and detail HTTP routes.** Add
  `GET /api/v1/nests` and `GET /api/v1/nests/{nest_id}`. Parse and validate
  `q` (trimmed, 1–200 characters), repeatable `tag` (max 10) and `feature`
  (max 32), `api_version`, `sort`, `limit` (1–100, default 50), and `cursor`.
  Return the shared `{items, page}` envelope with `prev: null` and the standard
  error envelope: `400 invalid_request` for bad parameters, `400 invalid_cursor`
  for bad cursors, `404 not_found` for unknown/delisted detail, `503
  unavailable` when search is not wired. Wire the service in `main` and add
  handler tests plus golden-fixture checks.

- [ ] **Task 4 — Empty states, seed script, and documentation.** Add a
  development-only seed script with sample `listed` and `unreachable` nests and
  one delisted record, plus a `make seed` target. Cover the empty list and
  empty page envelope in tests. Write ADR-0005 for indexing, keyset cursors, and
  expiry; update architecture, security, deployment, README, and PLAN docs.

- [ ] **Task 5 — Verification and hand-off.** Run `make check`, the PostgreSQL
  integration suite, `go test -race ./...`, and the protocol contract check;
  smoke the endpoints against PostgreSQL and the seed data; review the final
  diff; update `docs/PLAN.md`, this file, and `docs/PROGRESS.md` with a complete
  hand-off. Commit each task with a conventional message.

## Design notes

- Text search uses `to_tsvector('simple', ...)` so names and descriptions in any
  language are indexed without stemming. `q` is a literal filter, not a query
  language: `plainto_tsquery` handles whitespace-separated terms, and escaped
  `ILIKE` substring matching lets the trigram indexes find partial words. There
  is no FTS operator pass-through.
- The protocol fixes the public ordering (`name` ascending, `last_seen` and
  `created` newest first, `nest_id` as tie-breaker). Relevance ranking is
  therefore not exposed in v1; adding a `relevance` sort would be a protocol
  change. `q` filters results but does not reorder them.
- Pagination is keyset (no offsets) and forward-only: `page.next` is set when a
  further page exists and `page.prev` is `null`. This satisfies the shared
  page envelope without inventing backward-walk semantics the protocol does not
  define for this endpoint.
- A cursor contains only the last item's public sort key and `nest_id`, plus a
  filter fingerprint and expiry. It leaks nothing that the listing response does
  not already expose and cannot bypass the delisted filter.
- `pg_trgm` is created in `public` because it is a database-wide extension and
  test databases use per-test schemas. The test pool search path includes
  `public`; deployments must allow the migration role to create the extension.
- Delisted records are retained but excluded in SQL, not in the handler. The
  store `GetNest` continues to return every status for registry, health, and
  admin use; only `GetPublicNest` and `SearchNests` filter.
- Search rate limiting is F05 work; F04 does not add a new limiter.

## Acceptance criteria

- `0004_search` applies cleanly on an existing F03 database and on a fresh
  database, and creates the FTS/trigram/filter/sort indexes.
- `SearchNests` is fully parameterized, excludes `delisted`, returns `listed`
  and `unreachable`, and supports every documented filter with AND semantics.
- Every sort is deterministic with `nest_id` as tie-breaker; a keyset walk does
  not skip or duplicate records short of concurrent changes.
- Cursors are opaque, filter-bound, expiring, and reject tampering with
  `400 invalid_cursor`; changing filters, sort, or reusing an expired cursor
  fails.
- `GET /api/v1/nests` validates every documented parameter and returns the
  shared `{items, page}` envelope, including an empty `items` array.
- `GET /api/v1/nests/{nest_id}` returns `listed`/`unreachable` records and a
  `404 not_found` for unknown and delisted records without revealing existence.
- `q` never changes ordering, and SQL injection strings match nothing rather
  than broadening the result set.
- `make check`, `go test -race ./...`, the PostgreSQL integration suite, and
  the contract check pass.
- `docs/PROGRESS.md` contains a complete hand-off; every source file has the
  AGPL header.

## Verification

- `make check`
- `TEST_DATABASE_URL='postgres://flock:flock-dev-only@localhost:5432/flock?sslmode=disable' make test-integration`
- `TEST_DATABASE_URL='postgres://flock:flock-dev-only@localhost:5432/flock?sslmode=disable' go test -race -count=1 ./...`
- `node ../protocol/scripts/contract-check.mjs --spec spec`
- `curl -fsS 'localhost:8081/api/v1/nests?q=example&limit=10'`
- `curl -fsS 'localhost:8081/api/v1/nests?tag=community&feature=media&api_version=v1'`
- `curl -fsS 'localhost:8081/api/v1/nests?sort=last_seen&limit=2'`
- `curl -i 'localhost:8081/api/v1/nests?cursor=bogus'`
- `curl -i 'localhost:8081/api/v1/nests/nst_01ARZ3NDEKTSV4RRFFQ69G5FAV'`
- `git diff --check`

## Stop rule

Do not start F05. Update `docs/PROGRESS.md` with a complete hand-off and stop.
