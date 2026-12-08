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

-- Health checks are scheduled in PostgreSQL so a restart or a second replica
-- resumes the schedule. Existing listings become due immediately; claiming is
-- batched, so the first cycle spreads the load.
ALTER TABLE nests
    ADD COLUMN next_check_at TIMESTAMPTZ NOT NULL DEFAULT now();

-- Delisted records are never health-checked and are excluded from the index.
CREATE INDEX nests_health_due_idx
    ON nests (next_check_at)
    WHERE status <> 'delisted';
