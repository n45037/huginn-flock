# ADR-0002: Signed registration and canonical payload bytes

Status: accepted
Date: 2026-12-08

## Context

A flock lists nests that it does not operate. Registration must prove control of
the nest identity key and the canonical nest URL without accounts, bearer
tokens, or a central authority. The protocol fixes the canonical byte string
and the challenge lifecycle; the flock implementation must not invent a second
format.

## Decision

- Every register, update, and delete action is preceded by
  `POST /api/v1/challenges`. A challenge is 32 random bytes, base64url without
  padding, valid for 300 seconds, single-use, and bound to one action, nest ID,
  and canonical URL.
- Only a SHA-256 hash of the challenge is stored. The plaintext value is
  returned once and never logged.
- The signed bytes are exactly
  `huginn-flock-v1\n{action}\n{nest_id}\n{url}\n{challenge}\n{timestamp}`,
  UTF-8 with LF separators and no trailing newline. The timestamp is the exact
  RFC 3339 string carried in the request.
- The flock verifies the Ed25519 signature before consuming the challenge. A
  failed signature leaves the challenge usable; a valid signature consumes it
  before any listing write.
- A signed timestamp must be within 300 seconds of the flock clock.
- Registration and update verify `{url}/.well-known/huginn` through the
  SSRF-safe client and require `nest.id`, `nest.public_url`, and `public_key` to
  match the signed action.
- Key rotation happens in place: the new key is published at the existing URL,
  and the update is signed by the new key. Moving a listing to a different URL
  requires the current listing key, so a document that merely reuses a victim's
  `nest_id` cannot hijack the listing. A URL and key cannot change in one
  action.
- Delete has no well-known fetch. It requires the signed `public_key` to equal
  the stored listing key and returns `409` for a delisted record.

## Consequences

- Replay requires a fresh challenge; captured bodies cannot be reused.
- The flock can rotate keys without an admin, but cannot move a listing to a
  new URL and key in one step. Two signed actions are required.
- A challenge is consumed even when well-known verification later fails, so
  the nest retries with a new challenge.
- Challenge issuance is bounded per nest and will be rate-limited per source in
  the moderation chunk.
