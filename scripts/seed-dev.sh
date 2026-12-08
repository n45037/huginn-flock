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

# Insert deterministic development listings so the public list/detail endpoints
# have something to show. Never run this against production data.
set -eu

if [ "${FLOCK_ENV:-}" = "production" ]; then
    echo "seed-dev: refusing to run with FLOCK_ENV=production" >&2
    exit 1
fi

if [ -z "${FLOCK_DATABASE_URL:-}" ]; then
    echo "seed-dev: FLOCK_DATABASE_URL is required" >&2
    echo "seed-dev: example: export FLOCK_DATABASE_URL='postgres://flock:flock-dev-only@localhost:5432/flock?sslmode=disable'" >&2
    exit 1
fi

seed_sql=$(cat <<'SQL'
BEGIN;

INSERT INTO nests (
    nest_id, url, name, description, spec_version, public_key,
    api_versions, api_base_url, gateway_versions, gateway_url,
    features, limits, software, status, verified_at, last_seen_at,
    created_at, updated_at, next_check_at, consecutive_failures, last_error
) VALUES
(
    'nst_01ARZ3NDEKTSV4RRFFQ69G5FAV',
    'https://alpha.example.test',
    'Alpha Gaming',
    'A fictional gaming community used for local development.',
    '1.0.0-rc.1',
    '11qYAYKxCrfVS_7TyWQHOg7hcvPapiMlrwIaaPcHURo',
    ARRAY['v1'],
    'https://alpha.example.test/api/v1',
    ARRAY['1'],
    'wss://alpha.example.test/gateway/v1',
    '{"media": true, "voice": true, "flock_registration": true}'::jsonb,
    '{"message_length": 4000, "attachment_mb": 25}'::jsonb,
    '{"name": "huginn-nest", "version": "0.1.0"}'::jsonb,
    'listed',
    now() - interval '2 minutes',
    now() - interval '2 minutes',
    now() - interval '30 days',
    now() - interval '2 minutes',
    now() + interval '1 day',
    0,
    NULL
),
(
    'nst_01ARZ3NDEKTSV4RRFFQ69G5FAW',
    'https://beta.example.test',
    'Beta Books',
    'A quiet reading and writing community.',
    '1.0.0-rc.1',
    '11qYAYKxCrfVS_7TyWQHOg7hcvPapiMlrwIaaPcHURo',
    ARRAY['v1'],
    'https://beta.example.test/api/v1',
    ARRAY['1'],
    'wss://beta.example.test/gateway/v1',
    '{"media": true, "flock_registration": true}'::jsonb,
    '{"message_length": 4000, "attachment_mb": 10}'::jsonb,
    '{"name": "huginn-nest", "version": "0.1.0"}'::jsonb,
    'listed',
    now() - interval '15 minutes',
    now() - interval '15 minutes',
    now() - interval '12 days',
    now() - interval '15 minutes',
    now() + interval '1 day',
    0,
    NULL
),
(
    'nst_01ARZ3NDEKTSV4RRFFQ69G5FAX',
    'https://gamma.example.test',
    'Gamma Guild',
    'Competitive gaming and voice chat for the local demo.',
    '1.0.0-rc.1',
    '11qYAYKxCrfVS_7TyWQHOg7hcvPapiMlrwIaaPcHURo',
    ARRAY['v1', 'v2'],
    'https://gamma.example.test/api/v1',
    ARRAY['1'],
    'wss://gamma.example.test/gateway/v1',
    '{"media": true, "voice": true, "video": true, "flock_registration": true}'::jsonb,
    '{"message_length": 8000, "attachment_mb": 50}'::jsonb,
    '{"name": "huginn-nest", "version": "0.2.0"}'::jsonb,
    'listed',
    now() - interval '1 hour',
    now() - interval '1 hour',
    now() - interval '3 days',
    now() - interval '1 hour',
    now() + interval '1 day',
    0,
    NULL
),
(
    'nst_01ARZ3NDEKTSV4RRFFQ69G5FAY',
    'https://offline.example.test',
    'Offline Commons',
    'An intentionally unreachable listing for health-state demos.',
    '1.0.0-rc.1',
    '11qYAYKxCrfVS_7TyWQHOg7hcvPapiMlrwIaaPcHURo',
    ARRAY['v1'],
    'https://offline.example.test/api/v1',
    ARRAY['1'],
    'wss://offline.example.test/gateway/v1',
    '{"media": true, "flock_registration": true}'::jsonb,
    NULL,
    NULL,
    'unreachable',
    now() - interval '1 day',
    now() - interval '1 day',
    now() - interval '8 days',
    now() - interval '1 day',
    now() + interval '1 day',
    3,
    'well-known fetch failed: connection refused'
),
(
    'nst_01ARZ3NDEKTSV4RRFFQ69G5FAZ',
    'https://hidden.example.test',
    'Hidden Nest',
    'A delisted listing. It must never appear in public responses.',
    '1.0.0-rc.1',
    '11qYAYKxCrfVS_7TyWQHOg7hcvPapiMlrwIaaPcHURo',
    ARRAY['v1'],
    'https://hidden.example.test/api/v1',
    ARRAY['1'],
    'wss://hidden.example.test/gateway/v1',
    '{"media": true, "flock_registration": true}'::jsonb,
    NULL,
    NULL,
    'delisted',
    now() - interval '10 days',
    now() - interval '10 days',
    now() - interval '20 days',
    now() - interval '10 days',
    now() + interval '1 day',
    0,
    NULL
)
ON CONFLICT (nest_id) DO NOTHING;

INSERT INTO nest_tags (nest_id, tag) VALUES
    ('nst_01ARZ3NDEKTSV4RRFFQ69G5FAV', 'community'),
    ('nst_01ARZ3NDEKTSV4RRFFQ69G5FAV', 'gaming'),
    ('nst_01ARZ3NDEKTSV4RRFFQ69G5FAW', 'books'),
    ('nst_01ARZ3NDEKTSV4RRFFQ69G5FAW', 'community'),
    ('nst_01ARZ3NDEKTSV4RRFFQ69G5FAX', 'gaming'),
    ('nst_01ARZ3NDEKTSV4RRFFQ69G5FAY', 'community'),
    ('nst_01ARZ3NDEKTSV4RRFFQ69G5FAZ', 'gaming')
ON CONFLICT (nest_id, tag) DO NOTHING;

COMMIT;
SQL
)

if command -v psql >/dev/null 2>&1; then
    printf '%s\n' "$seed_sql" | psql "$FLOCK_DATABASE_URL" -v ON_ERROR_STOP=1 -q
else
    echo "seed-dev: psql not found; using docker compose postgres" >&2
    printf '%s\n' "$seed_sql" | docker compose exec -T postgres \
        psql -U "${POSTGRES_USER:-flock}" -d "${POSTGRES_DB:-flock}" \
        -v ON_ERROR_STOP=1 -q
fi

echo "seed-dev: sample listings inserted (4 public, 1 delisted)"
