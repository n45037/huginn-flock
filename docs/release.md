# Release — Huginn Flock

Status: F08, v1 release process. Federation (F07) is deferred post-v1; the
flock continues to advertise `features.federation: false`.

## Versioning

Two versions are independent:

| Version | Example | Source |
|---|---|---|
| Flock software | `flock-v0.1.0` | Git tag, `main.version` in the binary, OCI label |
| Protocol contract | `1.0.0-rc.1` | `SPEC_VERSION`, `spec/SPEC_VERSION` |

A flock release tag is `flock-vMAJOR.MINOR.PATCH`. The protocol tag remains
`spec-v1.x` and is owned by `huginn-protocol`. A flock release never moves a
protocol tag; it records the vendored `SPEC_VERSION` and the `spec/` manifest.

The first v1-scope flock release should be `flock-v0.1.0`: all public and admin
features are implemented, federation is deferred, and the protocol snapshot is
`1.0.0-rc.1`.

## Preconditions

- Clean working tree on `main` (or the release branch).
- PostgreSQL 18 reachable through `TEST_DATABASE_URL`.
- A sibling `../protocol` checkout with the pinned release tag and `npm ci`
  already run.
- Docker available for the image build.
- `SPEC_VERSION` matches `spec/SPEC_VERSION` and the protocol contract check.
- No uncommitted secrets, dumps, `.env`, or `flock.toml`.

## Release check

```bash
export TEST_DATABASE_URL='postgres://flock:flock-dev-only@localhost:5432/flock?sslmode=disable'
make release-check
```

The script refuses a dirty tree and runs:

1. `make check` (vet, golangci-lint, tests, build).
2. `make test-integration` (store, health, e2e).
3. `go test -race -count=1 ./...`.
4. `node ../protocol/scripts/contract-check.mjs --spec spec`.
5. `make docker-build` with the current version and revision.

It does not tag, push, or publish anything.

## Tag and publish

After the release check is green and reviewed:

```bash
git tag -a flock-v0.1.0 -m "Huginn Flock v0.1.0 (protocol 1.0.0-rc.1)"
git push origin main
git push origin flock-v0.1.0
```

Build and publish the image (example registry):

```bash
make docker-build VERSION=flock-v0.1.0 REVISION="$(git rev-parse --short HEAD)"
docker tag huginn-flock:flock-v0.1.0 ghcr.io/n45037/huginn-flock:flock-v0.1.0
docker push ghcr.io/n45037/huginn-flock:flock-v0.1.0
docker tag huginn-flock:flock-v0.1.0 ghcr.io/n45037/huginn-flock:latest
docker push ghcr.io/n45037/huginn-flock:latest
```

The image labels include the title, description, version, revision, source, and
AGPL-3.0-or-later license. The image includes a `HEALTHCHECK` against `/readyz`
using `FLOCK_PORT` (default `8081`).

AGPL compliance: ship the `LICENSE` and a source link in the release notes; the
container image and published source must correspond to the same commit.

## Rollback

- Redeploy the previous image tag. Migrations are forward-only; do not run an
  old binary that expects a schema the database no longer has.
- Restore a verified backup into a new database with `scripts/restore.sh`, then
  point the previous image at it.
- Preserve `admin_audit` and reports; they are part of the operational record.
- Never move or delete a published `flock-v*` or `spec-v*` tag.

## Release checklist

- [ ] `plans/08-hardening-release.md` tasks are checked.
- [ ] `docs/PROGRESS.md` hand-off is current.
- [ ] `make release-check` passes on a clean tree.
- [ ] `SPEC_VERSION` matches the vendored snapshot and contract check.
- [ ] `features.federation` is `false`; no F07 code is present.
- [ ] Metrics are disabled by default; any production metrics listener is
  private and firewalled.
- [ ] `FLOCK_TRUST_PROXY` is off unless an explicit trusted-proxy allowlist is
  configured.
- [ ] Admin tokens and the report hash salt come from a secret manager; no
  defaults or `.env` files are shipped.
- [ ] Backups are configured and a restore has been tested.
- [ ] Release notes include the license, source link, protocol version, and
  known deferrals.

## Known deferrals

- Federation (F07) is blocked on a protocol contract and is not part of v1.
- Distributed rate limits and shared health coordination are not implemented;
  limits are per process.
- Distributed tracing/OTLP export is not implemented. Structured logs and
  `X-Request-ID` provide request correlation; metrics are on the private
  listener.
- The vendored protocol adoption tables predate F02 and are stale; the owning
  `huginn-protocol` repository must refresh them.
- No audit-log endpoint or online admin-token rotation exists in v1.
