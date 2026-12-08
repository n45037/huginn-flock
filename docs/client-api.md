# Client API integration

Status: F06, applies to flock REST v1 (`1.0.0-rc.1`).

This is the client-facing entry point for a Huginn flock. It describes how a
native client finds a flock, searches its public directory, fetches a listing,
and treats the result without trusting the flock for nest identity. The
normative wire contract stays in the pinned protocol snapshot:

- [OpenAPI: flock v1](../spec/openapi/flock.v1.yaml)
- [Flock behavior](../spec/docs/flock.md)
- [REST conventions](../spec/docs/conventions.md)
- [Error catalog](../spec/docs/errors.md)
- [JSON Schemas](../spec/schemas/flock/)

Do not copy those documents into an implementation and let them drift. Generate
or hand-write types from the pinned snapshot, and ignore unknown fields,
headers, and error codes as the conventions require.

Every ID, key, token, signature, and hostname below is a test-only value.

## 1. Find a flock

A flock URL is an absolute HTTPS URL with no query or fragment. A client MAY
ship with a default flock and MUST support configuring multiple independent
flocks. Direct nest URLs and invite links always remain valid discovery paths,
even when every flock is down.

Fetch the public discovery document:

```http
GET /.well-known/huginn-flock.json HTTP/1.1
Host: flock.example.test
Accept: application/json
```

```json
{
  "spec_version": "1.0.0-rc.1",
  "flock": {
    "name": "Example Flock",
    "description": "A test-only public directory.",
    "public_url": "https://flock.example.test",
    "software": {
      "name": "huginn-flock",
      "version": "0.1.0"
    }
  },
  "api": {
    "versions": ["v1"],
    "base_url": "https://flock.example.test/api/v1"
  },
  "features": {
    "reports": true,
    "federation": false
  },
  "limits": {
    "max_tags": 10,
    "health_check_interval_ms": 300000,
    "report_max_length": 2000
  }
}
```

Rules:

- Treat `spec_version` as a hint. If the client does not recognize it, continue
  when `api.versions` contains a version the client supports.
- Use `api.base_url` as the versioned REST base. The current version is `v1`.
- `features.reports` gates the public report endpoint. `federation` is `false`
  in v1.
- `limits` is informational. `health_check_interval_ms` is the flock's base
  health-check period, not a promise about any single listing.
- Reject a flock whose well-known document is missing, malformed, or advertises
  no supported API version. Cache the document for `max-age=300`; do not poll
  it on every search.

Health endpoints are public and unauthenticated:

| Endpoint | Meaning |
|---|---|
| `GET /healthz` | Process liveness. `200 {"status":"ok"}` |
| `GET /readyz` | PostgreSQL reachability and search readiness. `200 {"status":"ready"}`, or `503 unavailable` |

Use `/readyz` before showing a flock as usable in the client. A `503` is a
temporary flock outage, not a reason to delete the user's configured flock URL.

## 2. Search listings

```http
GET /api/v1/nests?q=gaming&tag=community&feature=media&api_version=v1&sort=last_seen&limit=20
```

| Parameter | Rules |
|---|---|
| `q` | Optional text, 1–200 characters after trimming. Matches name and description case-insensitively. Treated as literal text, not an FTS expression. Does not change ordering. |
| `tag` | Repeatable lowercase slug. Every supplied tag must be present (AND). At most 10. |
| `feature` | Repeatable feature flag. Every supplied flag must be `true` (AND). At most 32. |
| `api_version` | Optional exact value such as `v1`; matches when the listing's `api.versions` contains it. |
| `sort` | `name` (default), `last_seen`, or `created`. |
| `limit` | 1–100, default 50. |
| `cursor` | Opaque value from `page.next`. Omit it for the first page. |

The response envelope is shared with the rest of the protocol:

```json
{
  "items": [
    {
      "nest_id": "nst_01ARZ3NDEKTSV4RRFFQ69G5FAV",
      "url": "https://nest.example.test",
      "name": "Example Nest",
      "description": "A test-only nest used in fixtures.",
      "icon_url": "https://nest.example.test/icon.png",
      "tags": ["gaming", "community"],
      "spec_version": "1.0.0-rc.1",
      "public_key": "11qYAYKxCrfVS_7TyWQHOg7hcvPapiMlrwIaaPcHURo",
      "api": {
        "versions": ["v1"],
        "base_url": "https://nest.example.test/api/v1"
      },
      "gateway": {
        "versions": ["1"],
        "url": "wss://nest.example.test/gateway/v1"
      },
      "features": {
        "media": true,
        "voice": true,
        "video": false,
        "flock_registration": true
      },
      "limits": {
        "message_length": 4000,
        "attachment_mb": 25
      },
      "software": {
        "name": "huginn-nest",
        "version": "0.1.0"
      },
      "status": "listed",
      "verified_at": "2026-12-08T12:00:00.000Z",
      "last_seen_at": "2026-12-08T12:15:00.000Z",
      "created_at": "2026-12-08T12:00:00.000Z",
      "updated_at": "2026-12-08T12:15:00.000Z"
    }
  ],
  "page": {
    "next": null,
    "prev": null,
    "has_more": false
  }
}
```

Pagination rules:

- `page.next` is `null` on the last page; otherwise pass it as `cursor` on the
  next request and keep every other filter identical.
- Cursors are bound to the endpoint, sort, and exact filter set, and expire
  after 24 hours. A mismatch or expiry returns `400 invalid_cursor`; restart the
  walk from the first page.
- `page.prev` is always `null` in v1. There is no total count.
- Public results include `listed` and `unreachable` listings. Delisted records
  never appear. Show `unreachable` as a warning; do not silently drop it.
- Unknown listing fields must be ignored, not rejected.

## 3. Fetch one listing

```http
GET /api/v1/nests/nst_01ARZ3NDEKTSV4RRFFQ69G5FAV
```

The body is the same `FlockListing` object as one search item. An unknown ID and
a delisted ID both return `404 not_found`; do not try to distinguish them.
A malformed ID returns `400 invalid_request`.

## 4. Headers, errors, and retries

Every REST response should carry `Huginn-Spec-Version: 1.0.0-rc.1` and an
`X-Request-ID`. Clients may log both and must ignore versions they do not know.
Public JSON responses use `application/json`. The well-known document is
`public, max-age=300`; admin and authentication responses are `no-store`.

Errors always use the shared envelope:

```json
{
  "error": {
    "code": "invalid_request",
    "message": "The request body is invalid.",
    "details": {
      "field": "public_key"
    },
    "request_id": "test-request-id-0001"
  }
}
```

Client-relevant statuses:

| Status | Code | Meaning |
|---|---|---|
| `400` | `invalid_request` | Bad parameter or body. |
| `400` | `invalid_cursor` | Cursor malformed, expired, or filter-mismatched. Restart the walk. |
| `404` | `not_found` | Unknown or delisted listing. |
| `429` | `rate_limited` | Slow down. Honor `Retry-After` seconds. |
| `500` | `internal` | Unexpected flock failure. Retry with backoff. |
| `503` | `unavailable` | Flock or PostgreSQL temporarily unavailable. |

On `429`, wait for `Retry-After` and add jitter. Do not retry a `400` or `404`
without changing the request. Rate-limited routes also send
`X-RateLimit-Limit`, `X-RateLimit-Remaining`, and `X-RateLimit-Reset` (Unix
epoch seconds) on successful responses. Do not log full request bodies, tokens,
or signatures.

## 5. Trust rules

A flock is a discovery hint, not an authority. Before joining or showing a nest
as trusted:

1. Fetch `{url}/.well-known/huginn` directly from the listing's canonical
   `url` over HTTPS.
2. Require `nest.id` to equal the listing's `nest_id`, `nest.public_url` to
   equal the listing's `url`, and `public_key` to equal the listing's
   `public_key`.
3. Choose the highest REST and gateway versions supported by both sides.
4. If the direct fetch fails, show the nest as unreachable; do not fall back to
   flock metadata as identity proof.

The flock validates these fields when it registers and health-checks a listing,
but the client still verifies them because the flock is replaceable and may be
stale or malicious. Never send nest credentials or messages to a flock.

## 6. CORS and browser tooling

CORS is intentionally not enabled. The reference client is native and does not
send a browser `Origin`, so a permissive `Access-Control-Allow-Origin` policy
would add browser attack surface without a protocol requirement. Browser-based
development tools should use a same-origin proxy or run against a locally
proxied flock. A browser client would require a deliberate protocol and
deployment decision, not an implicit wildcard.

## 7. Not part of client discovery

Flock registration is a nest action: the nest obtains a challenge, signs the
canonical bytes with its Ed25519 key, and submits a signed action. A client does
not register a nest. Admin moderation and report queues are operator surfaces;
the public report endpoint is optional and gated by `features.reports`.
Federation and cross-flock search are not part of v1.
