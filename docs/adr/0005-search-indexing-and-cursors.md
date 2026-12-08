# ADR 0005 — Search indexing and opaque cursors

Status: accepted
Date: 2026-12-08
Supersedes: none

## Context

The public directory must search names and descriptions in any language,
filter by tags, feature flags, and API version, and paginate without offsets.
It must never expose delisted records. Every input is untrusted, and the
protocol fixes the public ordering: case-insensitive name ascending for
`name`, newest first for `last_seen` and `created`, with `nest_id` ascending as
the tie-breaker. The protocol also fixes the shared `{items, page}` envelope
and allows cursors to expire.

## Decision

- Full-text search uses a generated `search_vector` column:
  `to_tsvector('simple', name)` weighted A plus
  `to_tsvector('simple', description)` weighted B. The `simple` configuration
  avoids stemming assumptions for a multilingual directory. A partial GIN
  index covers non-delisted rows.
- Escaped `ILIKE` substring matching against name and description uses
  `pg_trgm` GIN indexes. `q` is treated as literal text: `plainto_tsquery`
  handles whitespace-separated terms, and `%`, `_`, and the escape character
  are escaped. No FTS operator syntax is accepted from clients.
- `features` uses a `jsonb_path_ops` GIN index and the containment operator;
  `api_versions` uses a GIN index and array membership; each repeated tag uses
  an `EXISTS` probe against an indexed `(tag, nest_id)` pair. Repeated filters
  are ANDed.
- Every index is partial on `status <> 'delisted'`, matching the public query
  predicate. Registry, health, and admin reads continue to use unfiltered store
  methods.
- Pagination is keyset-based, not offset-based. The store returns up to
  `limit + 1` rows; the service trims the page and emits a cursor only when the
  extra row exists. Pagination is forward-only: `page.next` walks to older
  listings for the time sorts and later names for `name`, and `page.prev` is
  always `null`.
- A cursor is base64url-encoded JSON carrying the protocol version, sort, a
  SHA-256 fingerprint of the normalized filter set, an expiry, the last item's
  sort key, and its `nest_id`. It is valid for 24 hours. Changing the query,
  tags, features, API version, or sort invalidates it with
  `400 invalid_cursor`; changing `limit` does not.
- Name cursors carry PostgreSQL's `lower(name)` value from the result row
  rather than a Go reimplementation of case mapping, so non-ASCII names cannot
  skip or duplicate records within a walk.
- Relevance ranking is not exposed. The protocol defines the only v1 sort
  values and their exact ordering; adding a relevance sort would be a protocol
  change. `q` filters results but does not reorder them.

## Consequences

- The migration requires permission to create the trusted `pg_trgm` extension
  in `public`, or a pre-created extension visible on the migration role's
  search path. Deployments that cannot install extensions must provision it
  before migrating.
- The generated `search_vector` and GIN indexes increase write cost and disk
  usage. That is acceptable for a public directory with infrequent writes.
- Cursors expire; clients restart a walk without a cursor instead of retrying
  an expired one forever. A cursor leaks only public sort keys and a nest ID it
  could have already seen.
- Concurrent renames or status changes can move items within an active walk;
  the protocol permits this short of concurrent deletion. Deleted or delisted
  records simply disappear.
- No total counts are returned, because the shared page schema has no count
  field and counting a filtered FTS query is not cheap.

## References

- [Protocol: search and detail](../../spec/docs/flock.md)
- [Protocol: cursor pagination](../../spec/docs/conventions.md)
- [Listing list schema](../../spec/schemas/flock/listing-list-response.yaml)
- [Page schema](../../spec/schemas/common/page.yaml)
