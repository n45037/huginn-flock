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

-- Reshape the F01 placeholder tables into the protocol 1.0.0-rc.1 listing
-- model. F01 exposed no write endpoints, so these tables are expected to be
-- empty; the transforms below keep any accidental rows readable.

ALTER TABLE nests DROP CONSTRAINT IF EXISTS nests_status_check;
ALTER TABLE nests DROP CONSTRAINT IF EXISTS nests_url_key;

ALTER TABLE nests
    ALTER COLUMN description DROP NOT NULL,
    ALTER COLUMN description DROP DEFAULT,
    ADD COLUMN spec_version        TEXT NOT NULL DEFAULT '',
    ADD COLUMN api_base_url        TEXT NOT NULL DEFAULT '',
    ADD COLUMN gateway_url         TEXT NOT NULL DEFAULT '',
    ADD COLUMN feature_flags       JSONB NOT NULL DEFAULT '{}'::jsonb,
    ADD COLUMN limits              JSONB,
    ADD COLUMN software            JSONB,
    ADD COLUMN verified_at         TIMESTAMPTZ,
    ADD COLUMN last_error          TEXT,
    ADD COLUMN consecutive_failures INTEGER NOT NULL DEFAULT 0
        CHECK (consecutive_failures >= 0);

-- F01 stored feature names as a text array; the protocol listing uses an open
-- boolean map.
UPDATE nests
SET feature_flags = COALESCE(
    (SELECT jsonb_object_agg(feature, true) FROM unnest(features) AS f(feature)),
    '{}'::jsonb
);
ALTER TABLE nests DROP COLUMN features;
ALTER TABLE nests RENAME COLUMN feature_flags TO features;

ALTER TABLE nests RENAME COLUMN last_seen TO last_seen_at;

UPDATE nests
SET status = CASE status
    WHEN 'online'    THEN 'listed'
    WHEN 'unknown'   THEN 'listed'
    WHEN 'degraded'  THEN 'unreachable'
    WHEN 'offline'   THEN 'unreachable'
    WHEN 'delisted'  THEN 'delisted'
    ELSE 'unreachable'
END;
UPDATE nests SET verified_at = last_seen_at WHERE verified_at IS NULL;
ALTER TABLE nests ALTER COLUMN status SET DEFAULT 'listed';
ALTER TABLE nests ADD CONSTRAINT nests_status_check
    CHECK (status IN ('listed', 'unreachable', 'delisted'));

-- member_count is not part of the RC listing and cannot be derived from the
-- nest well-known document.
ALTER TABLE nests DROP COLUMN member_count;

-- A delisted record keeps its URL for moderation history but no longer blocks
-- a new nest from registering the same URL.
CREATE UNIQUE INDEX nests_url_active_key ON nests (url) WHERE status <> 'delisted';
CREATE INDEX nests_created_at_idx ON nests (created_at DESC);

-- Challenge records now bind the action and canonical URL. Remove duplicate
-- hashes before adding the unique index; F01 never issued challenges.
WITH ranked AS (
    SELECT id, row_number() OVER (PARTITION BY challenge_hash ORDER BY created_at) AS rn
    FROM registration_challenges
)
DELETE FROM registration_challenges WHERE id IN (SELECT id FROM ranked WHERE rn > 1);

ALTER TABLE registration_challenges
    ADD COLUMN action TEXT NOT NULL DEFAULT 'register',
    ADD COLUMN url    TEXT NOT NULL DEFAULT '';
ALTER TABLE registration_challenges ADD CONSTRAINT registration_challenges_action_check
    CHECK (action IN ('register', 'update', 'delete'));
CREATE UNIQUE INDEX registration_challenges_hash_key
    ON registration_challenges (challenge_hash);
CREATE INDEX registration_challenges_active_idx
    ON registration_challenges (nest_id, expires_at) WHERE used_at IS NULL;
