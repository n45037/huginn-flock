# Vendored protocol snapshot

This directory is the pinned `huginn-protocol` snapshot vendored at
`1.0.0-rc.1`. The protocol repository is normative. Do not hand-edit anything
here; run `make sync-spec` to replace the snapshot.

## Provenance

| Field | Value |
|---|---|
| Spec version | `1.0.0-rc.1` |
| Source repository | `huginn-protocol` |
| Source tag | `spec-v1.0.0-rc.1` |
| Source tag commit | `00e72be93f7aced3d29084d5a982696a52eae4ab` |
| Source content commit | `12c5091173c7c88151eb70a259e91901fda7bc2a` |
| `manifest.json` SHA-256 | `6a09762d8d20739209ea94e11756774616f0623ee31f21b0957972ccbc153a5b` |

The machine-readable copy of these values lives in `SPEC_SOURCE`.
`make sync-spec` writes both files from the sibling `huginn-protocol` checkout.
Set `PROTOCOL_REPO` when the checkout is elsewhere.

## Contents

The snapshot contains the entire release artifact:

- `SPEC_VERSION`, `CHANGELOG.md`, `LICENSE`
- `openapi/`, `asyncapi/`, `schemas/`, `fixtures/`
- the contract documents under `docs/`, except `PLAN.md` and `PROGRESS.md`
- `manifest.json` with a SHA-256 for every contract file

## Contract check

The protocol repository owns the checker. From a workspace with both
repositories checked out:

```bash
node ../protocol/scripts/contract-check.mjs --spec spec
```

A passing check proves the vendored contract is intact. It does not prove the
flock implementation is correct.

## Rules

- Protocol changes start in `huginn-protocol`, then land here, then in nest and
  client.
- Never edit a file under `spec/` by hand. If the snapshot is wrong, fix the
  protocol repository and re-sync.
- The pinned version is recorded once here and in `SPEC_SOURCE`; the Go code
  reads `internal/protocol.SpecVersion`, which a test keeps in sync.
