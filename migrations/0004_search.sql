-- Huginn Flock — a replaceable public discovery service for self-hosted Huginn nests.
-- Copyright (C) 2026 Artemii Fedotov (n45037)
--
-- This program is free software: you can redistribute it and/or modify
-- it under the terms of the GNU Affero General Public License as published
-- by the Free Software Foundation, either version 3 of the License, or
-- (at your option) any later version.
--
-- This program is distributed in the hope that it will be useful,
-- but WITHOUT ANY WARRANTY; without even the implied warranty of
-- MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
-- GNU Affero General Public License for more details.
--
-- You should have received a copy of the GNU Affero General Public License
-- along with this program.  If not, see <https://www.gnu.org/licenses/>.

-- Public search runs only over listed and unreachable records. Every index is
-- partial on the same predicate so PostgreSQL can use it for the public query
-- and skip delisted rows entirely.

-- pg_trgm lives in public because it is a database-wide extension and test
-- databases use disposable schemas. Deployments must let the migration role
-- create trusted extensions, or pre-create pg_trgm in public.
CREATE EXTENSION IF NOT EXISTS pg_trgm WITH SCHEMA public;

-- The simple configuration avoids stemming assumptions for a multilingual
-- directory. The name is the strongest signal; the description is secondary.
ALTER TABLE nests
    ADD COLUMN search_vector TSVECTOR GENERATED ALWAYS AS (
        setweight(to_tsvector('simple'::regconfig, coalesce(name, '')), 'A') ||
        setweight(to_tsvector('simple'::regconfig, coalesce(description, '')), 'B')
    ) STORED;

CREATE INDEX nests_search_vector_idx
    ON nests USING gin (search_vector)
    WHERE status <> 'delisted';

-- Trigram indexes back escaped substring matching for partial words.
CREATE INDEX nests_name_trgm_idx
    ON nests USING gin (name gin_trgm_ops)
    WHERE status <> 'delisted';
CREATE INDEX nests_description_trgm_idx
    ON nests USING gin (description gin_trgm_ops)
    WHERE status <> 'delisted';

-- Feature flags are queried with the JSONB containment operator; api versions
-- with the array membership operator.
CREATE INDEX nests_features_gin_idx
    ON nests USING gin (features jsonb_path_ops)
    WHERE status <> 'delisted';
CREATE INDEX nests_api_versions_gin_idx
    ON nests USING gin (api_versions)
    WHERE status <> 'delisted';

-- Stable keyset ordering: case-insensitive name ascending, observation
-- timestamps newest first, with nest_id as the tie-breaker in every case.
CREATE INDEX nests_search_name_idx
    ON nests (lower(name), nest_id)
    WHERE status <> 'delisted';
CREATE INDEX nests_search_last_seen_idx
    ON nests (last_seen_at DESC, nest_id)
    WHERE status <> 'delisted';
CREATE INDEX nests_search_created_idx
    ON nests (created_at DESC, nest_id)
    WHERE status <> 'delisted';

-- Tag filters use EXISTS probes per supplied tag (AND semantics).
CREATE INDEX nest_tags_search_idx ON nest_tags (tag, nest_id);
