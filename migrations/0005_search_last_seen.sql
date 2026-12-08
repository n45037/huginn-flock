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

-- last_seen_at is a required public listing field and the sort key for the
-- last_seen ordering. Rows created before health checking may not have an
-- observation timestamp; backfill them from created_at so keyset cursors are
-- total and NULL ordering can never skip or duplicate a page.
UPDATE nests SET last_seen_at = created_at WHERE last_seen_at IS NULL;
ALTER TABLE nests ALTER COLUMN last_seen_at SET NOT NULL;
