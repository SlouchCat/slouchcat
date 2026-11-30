-- Live TV, stage 1b (concept 28, 07-datenmodell.md 3.2, 3.4, 7.4 and 11.2; 18 4.3): groups of
-- channels, dismissed duplicate pairs and the automatic refresh of a source.
--
--   live_groups               a group from a list (group-title, Xtream category) or an own group
--   live_group_channels       membership; a channel can be in many groups, once per group
--   live_duplicate_dismissals "Kein Duplikat": the pair is never suggested again (LA-07)
--
-- A group from a source carries source_id and source_key (the group-title or the Xtream category as
-- in the list). The foreign key has no action on purpose: before a source is deleted the service
-- turns its groups into own groups in the same transaction (07 3.4); a forgotten step fails the
-- delete instead of leaving a group without its source. Suggestions of duplicates are not stored;
-- they come per request from name_norm, tvg_id and url_fp (07 7.4).
--
-- live_sources gets the automatic refresh (LTV-018.01/.02) and the guard of an incomplete list
-- (LTV-018.22):
--   refresh_minutes   NULL: by hand only; 60 to 10080; never for a single stream or an uploaded
--                     file (07 3.2). The rule over two columns sits on the column (07 11.2, pattern
--                     00067), so the table needs no rebuild (risk R-1 of the plan of stage 1b).
--   refresh_at_minute minute of the day the refresh aims at, in the time zone of the job windows
--   next_refresh_at   the next run (Unix milliseconds); the index live_sources_due serves the planner
--   guard_incomplete  hold a list that lost more than a third (always on in stage 1b)
-- Existing sources stay "by hand only" (interpretation B-7): no unexpected fetch after the update.
--
-- Carry-over: every source with take_groups = 1 gets one group per distinct group_in_source of its
-- source entries, with the memberships of its channels (origin 'source'). The groups are ordered by
-- name (interpretation B-11). The name is the group-title without the spaces around it, like the
-- import (source_key stays as in the list). A deleted channel (a tombstone) joins no group.
--
-- Every child column of a foreign key leads an index without a condition on another column
-- (RD-04). Times are Unix milliseconds (UTC).

-- +goose Up
-- +goose NO TRANSACTION
PRAGMA foreign_keys=OFF;
BEGIN;

CREATE TABLE live_groups (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    name        TEXT    NOT NULL CHECK (length(name) BETWEEN 1 AND 200),
    source_id   INTEGER REFERENCES live_sources (id),
    -- group-title or Xtream category as in the list
    source_key  TEXT    CHECK (source_key IS NULL OR length(source_key) BETWEEN 1 AND 500),
    -- the own name of the administrator stays over an import
    name_locked INTEGER NOT NULL DEFAULT 0 CHECK (name_locked IN (0, 1)),
    visible     INTEGER NOT NULL DEFAULT 1 CHECK (visible IN (0, 1)),
    position    INTEGER NOT NULL CHECK (position >= 0),
    created_at  INTEGER NOT NULL,
    updated_at  INTEGER NOT NULL,
    CHECK ((source_id IS NULL) = (source_key IS NULL))
) STRICT;
CREATE UNIQUE INDEX live_groups_source ON live_groups (source_id, source_key) WHERE source_id IS NOT NULL;
CREATE INDEX live_groups_order ON live_groups (position, id);

CREATE TABLE live_group_channels (
    group_id   INTEGER NOT NULL REFERENCES live_groups (id) ON DELETE CASCADE,
    channel_id INTEGER NOT NULL REFERENCES live_channels (id),
    origin     TEXT    NOT NULL CHECK (origin IN ('source', 'manual')),
    PRIMARY KEY (group_id, channel_id)
) STRICT, WITHOUT ROWID;
CREATE INDEX live_group_channels_channel ON live_group_channels (channel_id);

CREATE TABLE live_duplicate_dismissals (
    channel_a  INTEGER NOT NULL REFERENCES live_channels (id),
    channel_b  INTEGER NOT NULL REFERENCES live_channels (id),
    created_at INTEGER NOT NULL,
    CHECK (channel_a < channel_b),
    PRIMARY KEY (channel_a, channel_b)
) STRICT, WITHOUT ROWID;
CREATE INDEX live_duplicate_dismissals_b ON live_duplicate_dismissals (channel_b);

ALTER TABLE live_sources ADD COLUMN refresh_minutes INTEGER CHECK (
    (refresh_minutes IS NULL OR refresh_minutes BETWEEN 60 AND 10080)
    AND (kind NOT IN ('single', 'm3u_file') OR refresh_minutes IS NULL));
ALTER TABLE live_sources ADD COLUMN refresh_at_minute INTEGER
    CHECK (refresh_at_minute IS NULL OR refresh_at_minute BETWEEN 0 AND 1439);
ALTER TABLE live_sources ADD COLUMN next_refresh_at INTEGER;
ALTER TABLE live_sources ADD COLUMN guard_incomplete INTEGER NOT NULL DEFAULT 1
    CHECK (guard_incomplete IN (0, 1));
CREATE INDEX live_sources_due ON live_sources (next_refresh_at)
    WHERE enabled = 1 AND refresh_minutes IS NOT NULL;

INSERT INTO live_groups (name, source_id, source_key, position, created_at, updated_at)
SELECT substr(trim(g.source_key), 1, 200), g.source_id, g.source_key,
       row_number() OVER (ORDER BY g.source_key COLLATE NOCASE, g.source_key, g.source_id) - 1,
       CAST(unixepoch('subsec') * 1000 AS INTEGER), CAST(unixepoch('subsec') * 1000 AS INTEGER)
FROM (SELECT DISTINCT s.source_id, s.group_in_source AS source_key
      FROM live_channel_streams AS s
      JOIN live_sources AS src ON src.id = s.source_id AND src.take_groups = 1
      WHERE s.group_in_source IS NOT NULL AND trim(s.group_in_source) <> '') AS g
ORDER BY 4;

INSERT INTO live_group_channels (group_id, channel_id, origin)
SELECT DISTINCT g.id, s.channel_id, 'source'
FROM live_channel_streams AS s
JOIN live_groups AS g ON g.source_id = s.source_id AND g.source_key = s.group_in_source
JOIN live_channels AS c ON c.id = s.channel_id AND c.deleted_at IS NULL;

COMMIT;
PRAGMA foreign_key_check;
PRAGMA foreign_keys=ON;
