# F07 — Federation

Status: **blocked on `huginn-protocol`**
Goal (future): let a flock opt in to pulling public listings from another flock,
dedupe by `nest_id`, keep direct registrations authoritative, attribute the
source, track freshness, and let an admin disable a peer or purge its copies.
Federation must never proxy messages, media, accounts, or moderation.

## Why this chunk is blocked

The vendored protocol snapshot `1.0.0-rc.1` explicitly excludes federation from
v1:

- `spec/docs/flock.md` section 1: "v1 flocks are independent directories.
  Federation is out of scope and the flock well-known document advertises
  `features.federation` as false."
- `spec/docs/flock.md` section 2: `features.federation` is false in v1.
- `spec/docs/flock.md` section 13: "Federation, cross-flock search, and
  cross-flock moderation are not part of v1. Adding them later requires an
  additive field or a new major version; it MUST NOT change the meaning of
  existing fields."

The flock therefore cannot implement F07 without inventing wire behavior:
there is no peer discovery/record schema, no signed federation payload or
canonical bytes, no public attribution/freshness field, no conflict rules for
peer copies, and no admin surface. `huginn-flock` must not add those unilaterally,
and the flock well-known document must keep `features.federation: false` until a
new protocol version says otherwise.

## Required protocol work before this chunk can start

A `huginn-protocol` chunk must define, with schemas, fixtures, OpenAPI, and
compatibility notes:

1. **Advertisement.** The well-known field or protocol version that enables
   federation, and how a peer discovers another flock's federation capability.
2. **Peer identity and trust.** How a peer is identified, whether peer records
   or listing bundles are signed, the canonical signing bytes, replay/timestamp
   rules, and whether a peer is configured out of band or discovered.
3. **Attribution and freshness.** A public way for clients and admins to see
   that a listing came from a peer flock and when it was last refreshed. This
   must be additive and must not change the meaning of existing listing fields.
4. **Conflict rules.** Direct registrations always win over peer copies;
   dedupe by `nest_id`; what happens on owner update/delete, delist/relist,
   peer disappearance, and stale copies; whether a peer copy can ever become
   authoritative.
5. **Admin and safety.** Whether moderation controls are config-only or new
   endpoints, peer-fetch SSRF/timeout/size limits, rate limits, and how peer
   data is purged without touching reports or audit history.

Until that exists, F07 has no safe implementation target.

## Planned tasks (after the protocol lands)

- [ ] **Task 1 — Peer schema, configuration, and SSRF-safe peer client.**
  Add a forward-only migration for `peers` and `peer_listings` (or the
  protocol-mandated shape), opt-in configuration, an enabled/disabled peer
  state, and a client that fetches peer data only through the SSRF-safe policy
  with deadlines, size caps, and no redirects to private addresses.

- [ ] **Task 2 — Ingestion worker and dedupe.** Pull public listings on a
  schedule, validate them against the pinned schemas, dedupe by `nest_id`,
  record source and freshness, and never overwrite a direct registration.
  Direct registration wins; owner updates/deletes and admin moderation keep
  their existing semantics.

- [ ] **Task 3 — Conflict, staleness, and failure handling.** Define and test
  peer down, duplicate, stale, revoked, and delisted cases. A peer failure must
  not delete local direct listings or block health checks. Freshness must be
  visible according to the protocol.

- [ ] **Task 4 — Admin controls and attribution.** Add the protocol-approved
  admin controls to disable a peer and purge its copies, and expose attribution
  and freshness exactly as the new protocol defines. Do not invent fields or
  endpoints before the protocol exists.

- [ ] **Task 5 — Documentation, verification, and hand-off.** Update
  architecture, deployment, security, compatibility, README, and PLAN; add
  fixtures/contract checks; run PostgreSQL integration, race, and live tests;
  update this file and `docs/PROGRESS.md`; commit each task.

## Acceptance criteria (future)

- Federation is opt-in, advertised only when the protocol allows it, and a
  flock with no peers behaves exactly like F06.
- Direct registrations always win over peer copies; `nest_id` dedupe is
  deterministic; owner updates/deletes and delists propagate correctly.
- A peer outage, stale copy, duplicate, or malicious payload cannot delete a
  direct listing, bypass the SSRF policy, or change existing v1 semantics.
- Attribution and freshness are visible only through protocol-defined fields.
- `make check`, the PostgreSQL integration suite, the race suite, the contract
  check, and federation tests pass.
- `docs/PROGRESS.md` has a complete hand-off; every source file has the AGPL
  header.

## Stop rule

Do not code F07 until the protocol defines federation. Record the protocol gap
in `docs/PROGRESS.md`; the change starts in `huginn-protocol`, then lands here.
