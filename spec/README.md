# Vendored protocol snapshot

This directory will hold the pinned snapshot of `huginn-protocol`: OpenAPI,
AsyncAPI, JSON Schemas, and fixtures. The protocol repository is normative.

Current state: **empty placeholder**. The protocol repository has not published
a spec version yet (protocol P01). `SPEC_VERSION` is `unreleased`.

## Rules

- Do not hand-edit files under `spec/`; run `make sync-spec`.
- `make sync-spec` copies `openapi/`, `asyncapi/`, `schemas/`, and `fixtures/`
  from the sibling protocol checkout and copies its `SPEC_VERSION`. Set
  `PROTOCOL_REPO` when the checkout is elsewhere.
- Protocol changes start in `huginn-protocol`, then land here. This repository
  must not invent endpoints, fields, or signature formats.
- Until a snapshot exists, the flock's `/.well-known/huginn-flock.json` shape is
  provisional and recorded as a gap in `docs/PROGRESS.md`.
