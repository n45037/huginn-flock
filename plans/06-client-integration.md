# F06 — Client integration

Status: in progress
Goal: make the flock usable by `huginn-client` without inventing wire behavior.
Publish the normative OpenAPI document and client-facing examples, state the
CORS/health decision for a native client, prove the full register → search →
fetch flow against PostgreSQL, and record the compatibility matrix between the
flock and nest versions. The flock remains a discovery hint: the client MUST
verify a nest directly before trusting it.
Prerequisites: F05 complete. `make check` green. PostgreSQL 18 reachable.
Read first: `AGENTS.md`, `docs/PLAN.md`, `docs/PROGRESS.md`,
`spec/docs/flock.md` sections 1, 2, 8, and 11, `spec/docs/compatibility.md`,
`spec/docs/errors.md`, `spec/openapi/flock.v1.yaml`,
`spec/schemas/flock/well-known.yaml`, `spec/schemas/flock/listing.yaml`,
`spec/schemas/flock/listing-list-response.yaml`,
`spec/schemas/common/page.yaml`, `internal/verify/client.go`,
`internal/http/server.go`, `docs/architecture.md`, this file.

## Tasks (5 max)

- [x] **Task 1 — Publish the OpenAPI contract and client examples.**
  Add `docs/client-api.md` as the client integration entry point. Link the
  normative documents under `spec/` (`openapi/flock.v1.yaml`,
  `docs/flock.md`, `docs/errors.md`, `docs/conventions.md`) instead of copying
  or rewriting the contract. Include complete, test-only examples for the
  well-known document, search with every filter and a cursor, listing detail,
  and the error envelope; use the golden fixtures as the source of the shapes.
  Document base URLs, `Huginn-Spec-Version`, `X-Request-ID`, `Retry-After`,
  cache headers, `404` semantics for unknown and delisted records, cursor
  binding/expiry, and the rule that a listing is a hint that MUST be verified
  directly with the nest. Update `README.md` to point at the guide and the
  vendored OpenAPI document.

- [x] **Task 2 — Verify the client-facing HTTP surface and CORS decision.**
  Keep the public discovery surface native-client friendly and unauthenticated:
  `/.well-known/huginn-flock.json`, `GET /api/v1/nests`, and
  `GET /api/v1/nests/{nest_id}`. Add `Cache-Control: no-store` to `/healthz`
  and `/readyz`, and keep the well-known document's `public, max-age=300`.
  Add HTTP tests asserting no cookies, no authentication requirement, the spec
  version header, cache policy, and JSON content types on the public endpoints;
  test that unknown and delisted detail lookups remain indistinguishable. Do
  not add CORS middleware: the reference client is native and CORS would be an
  implicit browser-origin policy the protocol does not define. Record that
  decision and the reverse-proxy/same-origin workaround for browser tooling in
  `docs/client-api.md` and `docs/deployment.md`.

- [x] **Task 3 — End-to-end register → search → fetch test.**
  Add `internal/e2e` integration tests that use a disposable PostgreSQL schema,
  the real store, the real SSRF-safe verifier with loopback HTTP enabled, the
  real registry and search services, and the real Fiber app. Start a fake nest
  that serves `/.well-known/huginn` over loopback HTTP, request a challenge
  through the HTTP API, sign the canonical bytes with Ed25519, register, search
  by name/tag/feature/API version, and fetch the detail. Assert the response
  shapes against the golden fixtures and that a delisted record returns `404`.
  Add the package to `make test-integration` and document the target in the
  README. The test must skip when `TEST_DATABASE_URL` is unset.

- [x] **Task 4 — Compatibility matrix with nest versions.**
  Add `docs/compatibility.md` for the flock. Record the vendored protocol
  snapshot (`1.0.0-rc.1`), flock REST API v1, and the nest well-known fields
  the flock validates (`spec_version`, non-empty `api.versions` and
  `gateway.versions`, `public_key`, `nest.id`, canonical `nest.public_url`).
  Explain what the flock stores and echoes, that it does not enforce a single
  nest version, how the `api_version` search filter behaves, and the client
  rule for unknown spec versions and unknown fields. Include a matrix for
  nest/client/flock combinations and a note that the protocol document
  `spec/docs/compatibility.md` remains normative and its adoption table is
  maintained in `huginn-protocol`, not here. Link the matrix from the README.

- [ ] **Task 5 — Documentation, verification, and hand-off.**
  Update `docs/architecture.md` with the client integration surface and the
  CORS decision, update `docs/PLAN.md` (chunk status and current state), and
  refresh the README status/quickstart. Run `make check`, the PostgreSQL
  integration suite (including the new e2e package), `go test -race ./...`, and
  the protocol contract check. Smoke the live well-known → search → detail flow
  against a running flock. Review the diff, check every new source file for the
  AGPL header, update this file and `docs/PROGRESS.md` with a complete
  hand-off, and commit each task with a conventional message.

## Design notes

- **Publishing the contract.** The protocol repository owns the OpenAPI and
  JSON Schemas; the flock vendors a pinned snapshot. F06 publishes the existing
  document through repository docs and examples rather than adding an
  undocumented HTTP endpoint that would have to resolve the snapshot's relative
  `$ref`s. A client that needs a machine-readable contract should vendor or
  generate from `spec/openapi/flock.v1.yaml`.
- **No CORS by default.** A native GPUI client does not send a browser `Origin`
  and does not enforce CORS. Adding permissive CORS would widen the browser
  attack surface without a protocol requirement. Browser-based tools should
  use a same-origin proxy. If a browser client becomes a product requirement,
  CORS is a protocol/deployment decision for a later chunk.
- **Health semantics.** `/healthz` is liveness only. `/readyz` reports whether
  the flock can reach PostgreSQL and is the endpoint a client or operator
  should use before expecting search to work. Both are public and must not leak
  database details.
- **E2E scope.** The test drives the same HTTP routes a client uses. It uses
  loopback HTTP and the real SSRF-safe client, which is the only production
  fetch path; the test must not bypass `internal/verify`. A fake nest keeps the
  test deterministic and avoids network access.
- **Compatibility.** The flock accepts any nest well-known document that
  satisfies the RC schema and identity binding. It does not require the nest to
  be on the exact same spec version as the flock. Listings expose the nest's
  advertised versions; the client decides whether a nest is usable. The
  `api_version` filter is an exact match against `api.versions`.
- **Snapshot boundary.** Do not edit `spec/`. If the client needs a field or
  endpoint that the RC does not define, record the gap in `docs/PROGRESS.md`;
  the change starts in `huginn-protocol`.
- **Known protocol-doc gap.** The vendored `spec/docs/adoption.md` and
  `spec/docs/compatibility.md` predate the F02 adoption and still describe the
  flock as a placeholder. That snapshot is immutable; the owning protocol
  repository must refresh its adoption tracking. The flock's own
  `docs/compatibility.md` records the actual state without editing `spec/`.

## Acceptance criteria

- `docs/client-api.md` gives a client developer everything needed to call the
  public API: base URL, well-known flow, search/detail, headers, errors,
  cursors, rate limits, and trust rules, with examples that match the golden
  fixtures.
- The public discovery endpoints remain unauthenticated and set no cookies;
  health endpoints are `no-store`; the well-known document stays cacheable.
  The CORS decision is recorded and tested at the surface level.
- The e2e test registers a nest against a fake well-known over loopback HTTP,
  finds it through search by text/tag/feature/API version, and fetches it by
  ID. Unknown and delisted records return `404`, and no response reveals a
  hidden record.
- `docs/compatibility.md` records the flock/nest/client version matrix and the
  behavior for unknown spec versions and fields, without editing `spec/`.
- `make check`, `TEST_DATABASE_URL=... make test-integration`,
  `TEST_DATABASE_URL=... go test -race -count=1 ./...`, and the protocol
  contract check pass.
- `docs/PROGRESS.md` contains a complete hand-off; every new source file has
  the AGPL header.

## Verification

- `make check`
- `TEST_DATABASE_URL='postgres://flock:flock-dev-only@localhost:5432/flock?sslmode=disable' make test-integration`
- `TEST_DATABASE_URL='postgres://flock:flock-dev-only@localhost:5432/flock?sslmode=disable' go test -race -count=1 ./...`
- `node ../protocol/scripts/contract-check.mjs --spec spec`
- `curl -fsS localhost:8081/.well-known/huginn-flock.json`
- `curl -fsS 'localhost:8081/api/v1/nests?q=gaming&tag=community&feature=media&api_version=v1'`
- `curl -i localhost:8081/api/v1/nests/nst_01ARZ3NDEKTSV4RRFFQ69G5FAV`
- `curl -i localhost:8081/healthz`, `curl -i localhost:8081/readyz`
- `git diff --check`

## Stop rule

Do not start F07. Update `docs/PROGRESS.md` with a complete hand-off and stop.
