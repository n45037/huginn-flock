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

# Restore a custom-format flock dump. This is destructive: it cleans existing
# objects in the target database. Prefer an empty, freshly created database.
# Set FLOCK_RESTORE_CONFIRM=restore only after verifying the dump and target.
set -eu
umask 077

if [ "$#" -ne 1 ]; then
    echo "usage: restore.sh <flock-YYYYmmdd-HHMMSS.dump>" >&2
    exit 2
fi
if [ -z "${FLOCK_DATABASE_URL:-}" ]; then
    echo "restore: FLOCK_DATABASE_URL is required" >&2
    exit 1
fi
if [ "${FLOCK_RESTORE_CONFIRM:-}" != "restore" ]; then
    echo "restore: refusing to modify the database without FLOCK_RESTORE_CONFIRM=restore" >&2
    echo "restore: verify the dump and target first; prefer a new empty database" >&2
    exit 1
fi
if [ ! -f "$1" ]; then
    echo "restore: dump not found: $1" >&2
    exit 1
fi
if ! command -v pg_restore >/dev/null 2>&1; then
    echo "restore: pg_restore was not found (install the PostgreSQL 18 client)" >&2
    exit 1
fi

pg_restore \
    --clean \
    --if-exists \
    --no-owner \
    --no-privileges \
    --single-transaction \
    --dbname="$FLOCK_DATABASE_URL" \
    "$1"

echo "restore: completed from $1" >&2
