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

CREATE TABLE nests (
    nest_id         TEXT PRIMARY KEY,
    url             TEXT NOT NULL UNIQUE,
    name            TEXT NOT NULL,
    description     TEXT NOT NULL DEFAULT '',
    icon_url        TEXT,
    public_key      TEXT NOT NULL,
    api_versions    TEXT[] NOT NULL DEFAULT '{}',
    gateway_versions TEXT[] NOT NULL DEFAULT '{}',
    features        TEXT[] NOT NULL DEFAULT '{}',
    member_count    BIGINT NOT NULL DEFAULT 0 CHECK (member_count >= 0),
    last_seen       TIMESTAMPTZ,
    status          TEXT NOT NULL DEFAULT 'unknown'
                    CHECK (status IN ('unknown', 'online', 'degraded', 'offline', 'delisted')),
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX nests_status_idx ON nests (status);
CREATE INDEX nests_last_seen_idx ON nests (last_seen);

CREATE TABLE nest_tags (
    nest_id TEXT NOT NULL REFERENCES nests (nest_id) ON DELETE CASCADE,
    tag     TEXT NOT NULL,
    PRIMARY KEY (nest_id, tag)
);

CREATE INDEX nest_tags_tag_idx ON nest_tags (tag);

CREATE TABLE registration_challenges (
    id             TEXT PRIMARY KEY,
    nest_id        TEXT NOT NULL,
    challenge_hash BYTEA NOT NULL,
    expires_at     TIMESTAMPTZ NOT NULL,
    used_at        TIMESTAMPTZ,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX registration_challenges_nest_id_idx ON registration_challenges (nest_id);
CREATE INDEX registration_challenges_expires_at_idx ON registration_challenges (expires_at);
