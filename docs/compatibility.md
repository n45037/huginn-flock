# Compatibility — Huginn Flock

Status: F06, applies to flock REST v1 and protocol snapshot `1.0.0-rc.1`.

This document records the versions the flock implements, the nest versions it
accepts and echoes, and what a client may rely on. The normative compatibility
rules remain in the pinned protocol document
[`spec/docs/compatibility.md`](../spec/docs/compatibility.md); if this document
and the protocol disagree, the protocol wins.

## 1. Current versions

| Component | Version | Notes |
|---|---|---|
| Vendored protocol snapshot | `1.0.0-rc.1` | `spec/`, recorded in `SPEC_VERSION` and `SPEC_SOURCE` |
| Flock well-known document | v1 | `GET /.well-known/huginn-flock.json` |
| Flock REST API | v1 | `/api/v1`; additive-only within v1 |
| Flock OpenAPI | `1.0.0-rc.1` | `spec/openapi/flock.v1.yaml` |
| Tested nest well-known | `1.0.0-rc.1` | the RC nest schema and identity binding |
| Tested nest REST API | `v1` | advertised by the test nest; stored and echoed |
| Tested nest gateway | `1` | advertised by the test nest; stored and echoed |

The flock has no separate release tag yet. The matrix describes the F06 working
tree; a release chunk will pin and publish concrete flock versions.

## 2. Nest versions the flock accepts

The flock validates every nest well-known document against the RC schema before
it creates or updates a listing. It does not require the nest's `spec_version`
to equal the flock's own snapshot. The checks are:

- `spec_version` is a semver-shaped string.
- `nest.id` is an `nst_` ULID and matches the signed action.
- `nest.public_url` is canonical and matches the signed URL.
- `public_key` is a raw 32-byte Ed25519 key and matches the signed action; it is
  required when `features.flock_registration` is true.
- `api.versions` is non-empty and contains values such as `v1`;
  `api.base_url` is an absolute `http`/`https` URL.
- `gateway.versions` is non-empty and contains values such as `1`;
  `gateway.url` is an absolute `ws`/`wss` URL.
- `features` is present; tags, timestamps, limits, software, and URLs satisfy
  their schema bounds.

| Nest `spec_version` | Flock behavior |
|---|---|
| `1.0.0-rc.1` | Tested and supported. |
| Another `1.x` semver | Accepted only if the document still satisfies the RC schema and identity binding. This is not a compatibility promise. |
| `2.x` or a breaking document shape | The RC flock does not claim support. A major protocol change requires a new flock implementation or an explicit upgrade. |

The flock stores a snapshot of the public nest metadata and returns it in search
and detail. It does not enforce that the nest's REST or gateway version matches
the client's capabilities; the client chooses using the advertised
`api.versions`, `gateway.versions`, and feature flags.

## 3. Client compatibility

A client that supports flock API v1 may use this flock if it follows these
rules:

- Fetch `/.well-known/huginn-flock.json`; require `api.versions` to contain a
  version it supports. Treat an unknown `spec_version` as a hint, not a hard
  failure.
- Ignore unknown JSON fields, response headers, and error codes. Do not reject
  a listing because it carries a newer additive field.
- Use `page.next` as the opaque `cursor` and keep the filter set and sort
  identical. Cursors are filter-bound and expire after 24 hours; restart the
  walk on `400 invalid_cursor`.
- Show `listed` and `unreachable` listings, with `unreachable` marked as a
  warning. Delisted and unknown listings are both `404 not_found`.
- Honor `Retry-After` on `429` and use jittered backoff on `500`/`503`.
- Verify the nest directly at `{url}/.well-known/huginn` and compare `nest.id`,
  `nest.public_url`, and `public_key` before trusting the listing.
- Support multiple flocks and keep direct nest URLs and invite links working
  with no flock configured.
- Do not depend on CORS; the reference client is native. Browser tooling needs
  a same-origin proxy.

The client is not required to be on the same spec version as the flock. It is
required to negotiate the flock API version and to verify nest identity itself.

## 4. Consumer matrix

| Consumer | Uses | Requires | Current state |
|---|---|---|---|
| `huginn-client` | well-known, search, detail | Flock API v1, direct nest verification | Client discovery is a later client chunk; the contract is ready |
| `huginn-nest` | challenge and signed register/update/delete | Flock registration flow, `/well-known/huginn` | Nest registration is a later nest chunk |
| Operator tooling | admin and report endpoints | Bearer token with `admin`/`read_only` | Implemented behind private networking; not part of client discovery |

## 5. Upgrade rules

- Flock v1 is additive-only: fields, endpoints, error codes, and status values
  are never removed or renamed.
- A new protocol snapshot is adopted by syncing `spec/`, updating the versions
  above, and passing the contract check and the end-to-end client flow.
- A breaking nest or flock change requires a new major version and a migration
  guide; it is never made in place in v1.
- Published protocol tags are immutable. A correction ships as a new patch
  version; it does not move the old tag.
- Unknown future fields and values are ignored by clients and preserved by
  implementations where the protocol says so.

## 6. Known documentation gap

The vendored `spec/docs/adoption.md` and `spec/docs/compatibility.md` were
written before F02 adopted the RC snapshot and still describe the flock as a
placeholder. The `spec/` snapshot is immutable at `1.0.0-rc.1`; the owning
`huginn-protocol` repository must refresh its adoption tracker. The flock's
actual state is:

- `spec/` is the complete `1.0.0-rc.1` snapshot.
- `SPEC_VERSION` is `1.0.0-rc.1`.
- The protocol contract check passes against the vendored snapshot.
- F06 adds the client flow and this operational matrix.

Do not fix that gap by editing `spec/`.
