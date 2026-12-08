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

# Gate a flock release. This does not tag or publish anything; it verifies the
# tree, tests, contract, and Docker build. See docs/release.md.
set -eu

repo_root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
cd "$repo_root"

if [ -n "$(git status --porcelain)" ]; then
    echo "release-check: working tree is not clean" >&2
    git status --short >&2
    exit 1
fi

if [ -z "${TEST_DATABASE_URL:-}" ]; then
    echo "release-check: TEST_DATABASE_URL is required" >&2
    exit 1
fi
if ! command -v node >/dev/null 2>&1; then
    echo "release-check: node is required for the protocol contract check" >&2
    exit 1
fi
if [ ! -f ../protocol/scripts/contract-check.mjs ]; then
    echo "release-check: ../protocol/scripts/contract-check.mjs was not found" >&2
    exit 1
fi
if [ ! -f SPEC_VERSION ] || [ ! -f spec/SPEC_VERSION ]; then
    echo "release-check: SPEC_VERSION or spec/SPEC_VERSION is missing" >&2
    exit 1
fi
if [ "$(cat SPEC_VERSION)" != "$(cat spec/SPEC_VERSION)" ]; then
    echo "release-check: SPEC_VERSION and spec/SPEC_VERSION disagree" >&2
    exit 1
fi
if ! command -v docker >/dev/null 2>&1; then
    echo "release-check: docker is required" >&2
    exit 1
fi

echo "release-check: make check" >&2
make check

echo "release-check: PostgreSQL integration suite" >&2
make test-integration

echo "release-check: race suite" >&2
TEST_DATABASE_URL="$TEST_DATABASE_URL" go test -race -count=1 ./...

echo "release-check: protocol contract" >&2
node ../protocol/scripts/contract-check.mjs --spec spec

version=$(git describe --tags --always 2>/dev/null || echo dev)
revision=$(git rev-parse --short HEAD 2>/dev/null || echo unknown)
echo "release-check: docker build version=$version revision=$revision" >&2
make docker-build VERSION="$version" REVISION="$revision"

echo "release-check: OK (version=$version spec=$(cat SPEC_VERSION))" >&2
