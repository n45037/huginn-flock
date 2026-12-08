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

# Create a custom-format PostgreSQL backup for the flock. The dump is written
# with mode 0600; never commit it or place it in the repository.
set -eu
umask 077

if [ -z "${FLOCK_DATABASE_URL:-}" ]; then
    echo "backup: FLOCK_DATABASE_URL is required" >&2
    exit 1
fi
if ! command -v pg_dump >/dev/null 2>&1; then
    echo "backup: pg_dump was not found (install the PostgreSQL 18 client)" >&2
    exit 1
fi

out_dir=${1:-${FLOCK_BACKUP_DIR:-}}
if [ -z "$out_dir" ]; then
    if [ -z "${HOME:-}" ]; then
        echo "backup: pass an output directory or set FLOCK_BACKUP_DIR" >&2
        exit 1
    fi
    out_dir="$HOME/flock-backups"
fi

mkdir -p "$out_dir"
timestamp=$(date -u +%Y%m%d-%H%M%S)
target="$out_dir/flock-$timestamp.dump"
if [ -e "$target" ]; then
    echo "backup: $target already exists" >&2
    exit 1
fi

tmp="$target.tmp"
trap 'rm -f "$tmp"' EXIT HUP INT TERM
pg_dump \
    --format=custom \
    --no-owner \
    --no-privileges \
    --file="$tmp" \
    "$FLOCK_DATABASE_URL"
mv "$tmp" "$target"
trap - EXIT HUP INT TERM

echo "backup: wrote $target" >&2
printf '%s\n' "$target"
