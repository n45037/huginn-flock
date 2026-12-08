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

# Run a small read-only load test against a running flock with hey.
# Usage: ./scripts/load-test.sh [base-url]
set -eu

if ! command -v hey >/dev/null 2>&1; then
    echo "load-test: hey is required (go install github.com/rakyll/hey@latest)" >&2
    exit 1
fi

base=${1:-${LOAD_TEST_URL:-http://localhost:8081}}
duration=${LOAD_TEST_DURATION:-30s}
concurrency=${LOAD_TEST_CONCURRENCY:-20}
path=${LOAD_TEST_PATH:-/api/v1/nests?q=gaming&limit=20}

echo "load-test: $base$path duration=$duration concurrency=$concurrency" >&2
hey -z "$duration" -c "$concurrency" "$base$path"
