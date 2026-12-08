# F02 — Registry

Status: in progress
Goal: vendor the `huginn-protocol` `1.0.0-rc.1` snapshot, adopt the RC flock
well-known document and shared error envelope, and implement canonical nest
URLs, the SSRF-safe well-known client, single-use challenge issuance, signed
register/update/delete, and the listing data model.
Prerequisites: F01 complete. `make check` green. PostgreSQL 18 reachable.
Read first: `AGENTS.md`, `docs/PLAN.md`, `docs/PROGRESS.md`, `docs/flock.md`
inside `spec/`, this file.

## Tasks (5 max)

- [x] **Task 1 — Vendor the RC snapshot and adopt the shared envelope.** Build
  the `spec-v1.0.0-rc.1` snapshot from `huginn-protocol`, vendor the entire
  snapshot into `spec/` (contracts, docs, `CHANGELOG.md`, `LICENSE`,
  `manifest.json`), record the source tag, commit, and manifest SHA-256 in
  `spec/README.md`, and rewrite `scripts/sync-spec.sh` so it no longer copies
  only contract directories. Replace the provisional flock well-known document
  with the RC shape (`spec_version`, `flock`, `api`, `features`, `limits`), add
  `public_url`/`description`/health-interval configuration, and emit the shared
  `{error:{code,message,details,request_id}}` envelope plus
  `Huginn-Spec-Version` on responses.

- [x] **Task 2 — Canonical URL and SSRF-safe verification client.** Add
  `internal/nesturl` with the canonical URL rules from `docs/flock.md` section
  3: absolute HTTPS (loopback HTTP only when explicitly enabled), lowercase
  scheme/host, no default port, no userinfo/query/fragment/dot segments/trailing
  slash, ASCII or punycode host, and the 2048-character cap. Add
  `internal/verify` with a well-known client that resolves DNS, rejects
  loopback/private/link-local/multicast/unspecified/reserved/metadata addresses
  (including IPv4-mapped IPv6), re-validates every redirect (max two), uses a
  finite total deadline, caps the body at 64 KiB, requires JSON, and validates
  `nest.id`, `nest.public_url`, `public_key`, versions, tags, features, limits,
  and software against the signed action.

- [x] **Task 3 — Registry schema and store.** Add a forward-only migration that
  reshapes `nests` to the RC listing (description/icon nullable, `spec_version`,
  api/gateway versions and URLs, features, limits, software, status
  `listed`/`unreachable`/`delisted`, `verified_at`, `last_seen_at`), extends
  `registration_challenges` with `action`, `url`, and unique hashed challenges,
  and adds the ULID helper used by flock-owned IDs. Add store methods for
  challenge issue/lookup/consume and listing create/update/delete/get, including
  the active-URL uniqueness and conflict rules. Extend the migration
  integration test.

- [x] **Task 4 — Signed registry service.** Add `internal/registry` with
  challenge issuance (43-character base64url, 300 seconds, single-use, hashed at
  rest, bound to action/nest/url, bounded outstanding challenges) and the exact
  canonical signing bytes
  `huginn-flock-v1\n{action}\n{nest_id}\n{url}\n{challenge}\n{timestamp}` with
  no trailing newline. Verify Ed25519 before consuming the challenge, enforce
  the 300-second timestamp window, and implement register/update/delete
  semantics: existing `nest_id` conflict, verification failure `422`, update
  leaves the previous listing unchanged, delete is idempotent, and a delisted
  record cannot be owner-deleted or re-registered.

- [ ] **Task 5 — HTTP API, tests, and hand-off.** Wire
  `POST /api/v1/challenges`, `POST /api/v1/nests`, `PUT /api/v1/nests/{nest_id}`,
  and `DELETE /api/v1/nests/{nest_id}` with JSON/content-type validation and the
  shared error codes. Add unit and handler tests for signature failures,
  replay, expired challenges, duplicate registration, invalid and non-canonical
  URLs, SSRF rejection, and verification mismatch. Update architecture, security,
  and deployment docs; run `make check` and the PostgreSQL integration test;
  commit; update `docs/PROGRESS.md` with a complete hand-off.

## Acceptance criteria

- `spec/` contains the entire `1.0.0-rc.1` snapshot and its manifest hash
  matches `spec/manifest.json`; `SPEC_VERSION` is `1.0.0-rc.1`.
- `/.well-known/huginn-flock.json` validates against
  `spec/schemas/flock/well-known.yaml` and advertises the configured public URL,
  `v1`, `reports: false`, `federation: false`, and the health-check interval.
- Every non-2xx JSON response uses the shared error envelope with a stable code
  and the request ID; every response carries `Huginn-Spec-Version`.
- Non-canonical URLs are rejected with `400 invalid_request`; the flock never
  rewrites a signed URL.
- All outbound well-known fetches go through `internal/verify`; the client
  rejects non-public addresses, private redirects, oversized bodies, slow
  responses, and non-JSON content.
- A challenge is 43-character base64url, valid for 300 seconds, single-use,
  hashed at rest, and bound to one action, nest ID, and URL.
- A signed action is accepted only when the endpoint action, path nest ID, body
  nest ID, challenge binding, timestamp window, and Ed25519 signature all match;
  the signature is verified before the challenge is consumed.
- Register creates a `listed` listing with `verified_at`/`last_seen_at`; update
  replaces the snapshot and leaves it unchanged on verification failure; delete
  returns `204` after signature verification and `409` for a delisted record.
- `make check` is green, the PostgreSQL migration test passes, and each task has
  a conventional commit.

## Verification

- `make check`
- `TEST_DATABASE_URL='postgres://flock:flock-dev-only@localhost:5432/flock?sslmode=disable' make test-integration`
- `curl -fsS localhost:8081/.well-known/huginn-flock.json`
- `shasum -a 256 spec/manifest.json` matches `spec/README.md`
- `node ../protocol/scripts/contract-check.mjs --spec spec`
- `git diff --check`

## Stop rule

Do not start F03. Update `docs/PROGRESS.md` with a complete hand-off and stop.
