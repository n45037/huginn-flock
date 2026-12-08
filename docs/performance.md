# Performance — Huginn Flock

Status: F08, operational guidance for the F06 search contract. This document
does not change the API or the pinned protocol.

## Test shape

The plans below were captured on PostgreSQL 18 with 10,000 generated listings
(`Nest <i> Gaming`, tags `community` and alternating `gaming`, every listing
feature `media: true`) and 15,000 tag rows. `ANALYZE` was run after seeding.
The host was an Apple M1 Max running the development build. Absolute timings
are illustrative; index choices are the important part.

The `make bench` target seeds 500 listings into a disposable test schema and
runs the same query shapes through `internal/store`.

## Query shapes

All public search SQL is parameterized and starts with the same partial
visibility predicate:

```sql
status <> 'delisted'
```

The search indexes are partial on that predicate. A new public query must keep
the same SQL predicate or it cannot use them.

### Text search with name ordering

```sql
SELECT nest_id, lower(name)
FROM nests
WHERE status <> 'delisted'
  AND (
    search_vector @@ plainto_tsquery('simple', 'gaming')
    OR name ILIKE '%gaming%' ESCAPE '!'
    OR description ILIKE '%gaming%' ESCAPE '!'
  )
ORDER BY lower(name) ASC, nest_id ASC
LIMIT 51;
```

Broad term (`gaming` matches every row):

```text
Limit
  ->  Index Scan using nests_search_name_idx on nests
        Filter: (search_vector @@ ... OR name ~~* ... OR description ~~* ...)
        Buffers: shared hit=18
Execution Time: 0.398 ms
```

The planner walks the partial name-order index and filters until it has 51
rows. This is cheaper than opening three bitmap indexes when the term is broad.

A selective term can change the plan. With `9999` on this dataset it chose a
sequential scan with a sort (about 32 ms), because the `OR` across the FTS
vector and two trigram predicates is not cheaply indexable as one access path.
That is a deliberate trade-off for literal text search in v1; a future protocol
or search chunk can add a different matching strategy, but it is not a wire
change to tune later.

### Tag filter with name ordering

```sql
SELECT nest_id, lower(name)
FROM nests
WHERE status <> 'delisted'
  AND EXISTS (
    SELECT 1 FROM nest_tags nt
    WHERE nt.nest_id = nests.nest_id AND nt.tag = 'community'
  )
ORDER BY lower(name) ASC, nest_id ASC
LIMIT 51;
```

```text
Limit
  ->  Nested Loop
        ->  Index Scan using nests_search_name_idx on nests
        ->  Index Only Scan using nest_tags_search_idx on nest_tags nt
              Index Cond: ((tag = 'community') AND (nest_id = nests.nest_id))
              Index Searches: 51
Execution Time: 0.540 ms
```

The name-order index drives the walk and the `(tag, nest_id)` index verifies
each candidate. Repeated tags are ANDed with one `EXISTS` per tag.

### Last-seen ordering

```sql
SELECT nest_id, last_seen_at
FROM nests
WHERE status <> 'delisted'
ORDER BY last_seen_at DESC, nest_id ASC
LIMIT 51;
```

```text
Limit
  ->  Incremental Sort
        Sort Key: last_seen_at DESC, nest_id
        Presorted Key: last_seen_at
        ->  Index Scan Backward using nests_last_seen_idx on nests
              Filter: (status <> 'delisted'::text)
Execution Time: 0.246 ms
```

The index supplies `last_seen_at` order; the incremental sort only fixes the
`nest_id` tie-breaker within equal timestamps.

### Feature filter with last-seen ordering

```sql
SELECT nest_id, last_seen_at
FROM nests
WHERE status <> 'delisted'
  AND features @> '{"media": true}'::jsonb
ORDER BY last_seen_at DESC, nest_id ASC
LIMIT 51;
```

```text
Limit
  ->  Incremental Sort
        ->  Index Scan Backward using nests_last_seen_idx on nests
              Filter: ((status <> 'delisted'::text) AND (features @> '{"media": true}'::jsonb))
Execution Time: 0.273 ms
```

With a broad feature filter, walking the chosen sort index is cheaper than
opening the JSONB GIN index. A selective feature set can choose the GIN index
instead.

## Index inventory

| Index | Purpose |
|---|---|
| `nests_search_vector_idx` | GIN full-text search with the `simple` configuration |
| `nests_name_trgm_idx`, `nests_description_trgm_idx` | Escaped substring matching |
| `nests_features_idx` | JSONB feature containment |
| `nests_api_versions_idx` | API version array containment |
| `nest_tags_search_idx` | `(tag, nest_id)` tag filter and verification |
| `nests_search_name_idx` | Partial `lower(name)` order for non-delisted rows |
| `nests_search_last_seen_idx` | Partial `last_seen_at DESC` order |
| `nests_search_created_idx` | Partial `created_at DESC` order |

The last three are partial on `status <> 'delisted'`. Keep the predicate in the
store query; moving it into the handler would disable the indexes.

## Benchmarks

```bash
export FLOCK_DATABASE_URL='postgres://flock:flock-dev-only@localhost:5432/flock?sslmode=disable'
TEST_DATABASE_URL="$FLOCK_DATABASE_URL" make bench
```

The benchmark runs one iteration per query shape by default in CI-like use; use
`-benchtime=2s` manually for stable numbers. The current 500-row fixture on the
development machine is in the low milliseconds per query, dominated by the
`limit + 1` rows and batched tag hydration. Do not treat those numbers as a
capacity guarantee.

## Load test

Install `hey` and run against a migrated, seeded flock:

```bash
go install github.com/rakyll/hey@latest
LOAD_TEST_URL=http://localhost:8081 make load-test
# or: ./scripts/load-test.sh http://localhost:8081
```

Defaults are 20 concurrent workers for 30 seconds against
`/api/v1/nests?q=gaming&limit=20`. Override `LOAD_TEST_DURATION`,
`LOAD_TEST_CONCURRENCY`, or `LOAD_TEST_PATH`. Search is rate-limited per source
(120/minute by default); a single source will see `429` before the database is
saturated. Use multiple source addresses or raise the limit in a dedicated
test environment.

## Operations notes

- Rate limits are per process and per source. A load test from one address
  measures the limiter, not PostgreSQL. Use `X-RateLimit-*` headers to see the
  active window.
- The health checker competes for the same connection pool. Leave
  `FLOCK_DB_MAX_CONNS` above the worker count plus search concurrency.
- Metrics are on the private listener (`FLOCK_METRICS_ADDRESS`); watch request
  latency, in-flight requests, and health queue depth together.
- Cursors are forward-only and filter-bound. A page walk is many small queries;
  do not benchmark a single request as if it represented a full walk.
- Re-run `ANALYZE` after bulk seeding. The query planner depends on statistics,
  especially for tag/feature selectivity.
