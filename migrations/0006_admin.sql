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

-- Operator-issued admin tokens. Only the SHA-256 digest is stored; plaintext
-- tokens live in operator configuration. An empty active set disables the
-- admin API. Tokens are provisioned by the server at startup, never by a
-- public endpoint.
CREATE TABLE admin_tokens (
    id           TEXT PRIMARY KEY,
    token_hash   BYTEA NOT NULL UNIQUE CHECK (octet_length(token_hash) = 32),
    label        TEXT NOT NULL DEFAULT '',
    capabilities TEXT[] NOT NULL DEFAULT ARRAY['admin']::TEXT[],
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    revoked_at   TIMESTAMPTZ
);

-- Internal audit trail. v1 exposes no audit endpoint. actor is the admin token
-- ID, never the token or its digest.
CREATE TABLE admin_audit (
    id         TEXT PRIMARY KEY,
    actor      TEXT NOT NULL,
    action     TEXT NOT NULL,
    target     TEXT NOT NULL,
    metadata   JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX admin_audit_created_at_idx ON admin_audit (created_at DESC);
CREATE INDEX admin_audit_target_idx ON admin_audit (target, created_at DESC);

-- Abuse reports. There is deliberately no foreign key to nests: deleting a
-- listing must not delete its moderation history. Reports are retained until a
-- future purge policy removes closed reports.
CREATE TABLE reports (
    id            TEXT PRIMARY KEY,
    nest_id       TEXT NOT NULL,
    reason        TEXT NOT NULL CHECK (char_length(reason) BETWEEN 1 AND 64),
    details       TEXT CHECK (details IS NULL OR char_length(details) <= 2000),
    reporter_hash BYTEA NOT NULL CHECK (octet_length(reporter_hash) = 32),
    status        TEXT NOT NULL DEFAULT 'open'
        CHECK (status IN ('open', 'resolved', 'dismissed')),
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX reports_nest_created_idx ON reports (nest_id, created_at DESC);
CREATE INDEX reports_status_created_idx ON reports (status, created_at DESC, id);
CREATE INDEX reports_open_source_idx
    ON reports (nest_id, reporter_hash, created_at DESC)
    WHERE status = 'open';

-- Admin listing order: newest first with nest_id as the total tie-breaker.
CREATE INDEX nests_admin_created_idx ON nests (created_at DESC, nest_id);
