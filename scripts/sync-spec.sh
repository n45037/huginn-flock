#!/bin/sh
# Huginn Flock — a replaceable public discovery service for self-hosted Huginn nests.
# Copyright (C) 2026 Artemii Fedotov (n45037)
#
# This program is free software: you can redistribute it and/or modify
# it under the terms of the GNU Affero General Public License as published
# by the Free Software Foundation, either version 3 of the License, or
# (at your option) any later version.
#
# This program is distributed in the hope that it will be useful,
# but WITHOUT ANY WARRANTY; without even the implied warranty of
# MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
# GNU Affero General Public License for more details.
#
# You should have received a copy of the GNU Affero General Public License
# along with this program.  If not, see <https://www.gnu.org/licenses/>.

# Vendor the entire pinned huginn-protocol snapshot. The protocol repository is
# normative; this script only copies its release artifact and records where the
# copy came from. See spec/docs/adoption.md in the snapshot.
set -eu

repo_root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
protocol_repo=${PROTOCOL_REPO:-"$repo_root/../protocol"}

if [ ! -d "$protocol_repo" ]; then
    echo "sync-spec: protocol repository not found at $protocol_repo" >&2
    echo "sync-spec: set PROTOCOL_REPO to the huginn-protocol checkout" >&2
    exit 1
fi

if [ ! -f "$protocol_repo/SPEC_VERSION" ]; then
    echo "sync-spec: $protocol_repo/SPEC_VERSION is missing" >&2
    exit 1
fi

version=$(cat "$protocol_repo/SPEC_VERSION")
case "$version" in
    unreleased|"")
        echo "sync-spec: $protocol_repo/SPEC_VERSION is not a published version" >&2
        exit 1
        ;;
esac

# The snapshot must describe exactly this protocol version. Rebuild it when it
# is missing or stale.
snapshot="$protocol_repo/dist/spec-snapshot"
if [ ! -f "$snapshot/manifest.json" ] || [ ! -f "$snapshot/SPEC_VERSION" ] \
    || [ "$(cat "$snapshot/SPEC_VERSION")" != "$version" ]; then
    echo "sync-spec: building the snapshot in $protocol_repo"
    (cd "$protocol_repo" && make snapshot)
fi

# Never vendor a half-edited contract tree.
if [ -n "$(git -C "$protocol_repo" status --porcelain -- SPEC_VERSION CHANGELOG.md LICENSE openapi asyncapi schemas fixtures docs)" ]; then
    echo "sync-spec: the protocol contract tree has uncommitted changes" >&2
    echo "sync-spec: commit or discard them, then run 'make snapshot' again" >&2
    exit 1
fi

sha256_file() {
    if command -v sha256sum >/dev/null 2>&1; then
        sha256sum "$1" | awk '{print $1}'
    else
        shasum -a 256 "$1" | awk '{print $1}'
    fi
}

tag=$(git -C "$protocol_repo" describe --tags --exact-match 2>/dev/null || true)
if [ -z "$tag" ]; then
    echo "sync-spec: $protocol_repo is not at an exact version tag" >&2
    echo "sync-spec: check out the release tag before vendoring" >&2
    exit 1
fi
commit=$(git -C "$protocol_repo" rev-parse HEAD)
content_commit=$(git -C "$protocol_repo" rev-list -n1 "$tag" -- \
    SPEC_VERSION CHANGELOG.md LICENSE openapi asyncapi schemas fixtures docs \
    ':(exclude)docs/PLAN.md' ':(exclude)docs/PROGRESS.md')
if [ -z "$content_commit" ]; then
    content_commit=$commit
fi

rm -rf "$repo_root/spec"
mkdir -p "$repo_root/spec"
cp -R "$snapshot/." "$repo_root/spec/"
cp "$protocol_repo/SPEC_VERSION" "$repo_root/SPEC_VERSION"

manifest_hash=$(sha256_file "$repo_root/spec/manifest.json")

cat > "$repo_root/spec/SPEC_SOURCE" <<EOF
spec_version=$version
source_repository=huginn-protocol
source_tag=$tag
source_commit=$commit
source_content_commit=$content_commit
manifest_sha256=$manifest_hash
EOF

python3 - "$repo_root/spec/README.md" "$version" "$tag" "$commit" "$content_commit" "$manifest_hash" <<'PY'
import pathlib
import sys

target, version, tag, commit, content_commit, manifest_hash = sys.argv[1:]
text = f"""# Vendored protocol snapshot

This directory is the pinned `huginn-protocol` snapshot vendored at
`{version}`. The protocol repository is normative. Do not hand-edit anything
here; run `make sync-spec` to replace the snapshot.

## Provenance

| Field | Value |
|---|---|
| Spec version | `{version}` |
| Source repository | `huginn-protocol` |
| Source tag | `{tag}` |
| Source tag commit | `{commit}` |
| Source content commit | `{content_commit}` |
| `manifest.json` SHA-256 | `{manifest_hash}` |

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
"""
pathlib.Path(target).write_text(text, encoding="utf-8")
PY

echo "sync-spec: vendored $version ($manifest_hash)"
