-- Live TV («Fernsehen»), package 14 of concept 31 (plan section 20.3.2 and 20.3.3, ADR 0061): every
-- list and every Xtream login gets its channel list next to the offer. live_channels stays exactly
-- the offer; the list of a source is live_source_entries, its groups live_source_groups.
--
-- live_source_groups: one row per group of a source as the source names it (group-title, the Xtream
--   category; '' for entries without a group), unique per source. prefix is derived from the title
--   (two capitals, then ':' or '|', at most one space before the '|'; stored without the sign).
--   chosen: new entries of the group come into the offer. is_new: the group came with a sync.
--   group_id is the viewers' group new channels go to (SET NULL when it is deleted); group_name the
--   name the server gives the group when it makes it again. Both empty: no group.
-- live_source_entries: one entry of the list with the values of the source (addresses encrypted as on
--   live_channels, K31-S-01); list_number is tvg-chno or channel-number. prefix, quality and backup
--   are derived from the name; derived is the version of the rules they were computed with (0 =
--   not yet: SQLite has no regular expressions, the server fills them at start in portions).
--   is_new: came with a sync, not seen yet. kept_*: what stays when a channel leaves the offer.
-- live_channels.entry_id: the entry of a channel (NULL for the channel of a single address); an entry
--   removed after 14 days missing takes its channel along.
-- live_groups: source_title goes (the target of new channels is now per group of a source; the
--   column is UNIQUE, so the table is rebuilt and every id stays); origin_source_id is the source a
--   group came from (NULL = made by hand).
-- live_sources: disabled_groups goes (it is now «not chosen» on live_source_groups); list_version
--   counts every change of the list, sync_report is the JSON of the last sync (NULL = none or closed).
--
-- Takeover (20.3.3): per list or Xtream source one group per distinct group_title of its channels
-- and per name in disabled_groups; chosen unless the title is in disabled_groups. The target is the
-- group whose source_title equals the title without case, group_name its name; when the
-- administrator deleted that group, group_name is the title, as the server made it again so far.
-- Every channel of such a source becomes an entry (is_new 0, derived 0, drm from unplayable) and is
-- linked to it, so every channel stays in the offer with its number, groups, place, switch, keeping
-- warm, mapping and favourites. origin_source_id is the smallest source with a group of that title.
-- No UPDATE ... FROM (sqlc reads the migrations): correlated subqueries.

-- +goose Up
-- +goose NO TRANSACTION
PRAGMA foreign_keys=OFF;
BEGIN;

CREATE TABLE live_source_groups (
    id         INTEGER PRIMARY KEY,
    source_id  INTEGER NOT NULL REFERENCES live_sources (id) ON DELETE CASCADE,
    title      TEXT    NOT NULL CHECK (length(title) <= 100),
    prefix     TEXT    NOT NULL DEFAULT '',
    chosen     INTEGER NOT NULL DEFAULT 0 CHECK (chosen IN (0, 1)),
    is_new     INTEGER NOT NULL DEFAULT 0 CHECK (is_new IN (0, 1)),
    group_id   INTEGER REFERENCES live_groups (id) ON DELETE SET NULL,
    group_name TEXT    CHECK (group_name IS NULL OR length(group_name) BETWEEN 1 AND 100),
    created_at INTEGER NOT NULL,
    UNIQUE (source_id, title)
) STRICT;

CREATE INDEX live_source_groups_target ON live_source_groups (group_id) WHERE group_id IS NOT NULL;

INSERT INTO live_source_groups (source_id, title, chosen, created_at)
SELECT c.source_id, coalesce(c.group_title, ''), 1, min(c.created_at)
FROM live_channels AS c
JOIN live_sources AS s ON s.id = c.source_id AND s.kind IN ('list', 'xtream')
GROUP BY c.source_id, coalesce(c.group_title, '');

-- The names in disabled_groups: not chosen; a name no channel carries yet keeps its row, so the
-- source still names it (LiveSource.disabledGroups) and a later sync brings its channels in off.
UPDATE live_source_groups
SET chosen = 0
WHERE title IN (SELECT d.value FROM live_sources AS s, json_each(s.disabled_groups) AS d
                WHERE s.id = live_source_groups.source_id);

INSERT INTO live_source_groups (source_id, title, chosen, created_at)
SELECT s.id, d.value, 0, s.created_at
FROM live_sources AS s, json_each(s.disabled_groups) AS d
WHERE s.kind IN ('list', 'xtream') AND d.type = 'text' AND length(d.value) BETWEEN 1 AND 100
ON CONFLICT (source_id, title) DO NOTHING;

UPDATE live_source_groups
SET prefix = CASE WHEN title GLOB '[A-Z][A-Z]:*' OR title GLOB '[A-Z][A-Z]|*' OR title GLOB '[A-Z][A-Z] |*'
                  THEN substr(title, 1, 2) ELSE '' END,
    group_id = (SELECT g.id FROM live_groups AS g WHERE g.source_title = live_source_groups.title COLLATE NOCASE)
WHERE title <> '';

UPDATE live_source_groups
SET group_name = coalesce((SELECT g.name FROM live_groups AS g WHERE g.id = live_source_groups.group_id), title)
WHERE title <> '';

CREATE TABLE live_source_entries (
    id                  INTEGER PRIMARY KEY,
    source_id           INTEGER NOT NULL REFERENCES live_sources (id) ON DELETE CASCADE,
    source_key          TEXT    NOT NULL,
    source_group_id     INTEGER NOT NULL REFERENCES live_source_groups (id) ON DELETE CASCADE,
    name                TEXT    NOT NULL CHECK (length(name) BETWEEN 1 AND 100),
    tvg_id              TEXT,
    tvg_name            TEXT,
    list_number         INTEGER CHECK (list_number IS NULL OR list_number BETWEEN 1 AND 99999),
    logo_url_enc        TEXT,
    http_user_agent     TEXT,
    http_referrer       TEXT,
    stream_url_enc      TEXT    NOT NULL,
    drm                 INTEGER NOT NULL DEFAULT 0 CHECK (drm IN (0, 1)),
    prefix              TEXT    NOT NULL DEFAULT '',
    quality             TEXT    NOT NULL DEFAULT '' CHECK (quality IN ('', '4K', 'FHD', 'HD', 'SD', 'HEVC')),
    backup              INTEGER NOT NULL DEFAULT 0 CHECK (backup IN (0, 1)),
    derived             INTEGER NOT NULL DEFAULT 0 CHECK (derived >= 0),
    is_new              INTEGER NOT NULL DEFAULT 0 CHECK (is_new IN (0, 1)),
    missing_since       INTEGER,
    kept_own_name       TEXT    CHECK (kept_own_name IS NULL OR length(kept_own_name) BETWEEN 1 AND 100),
    kept_epg_source_id  INTEGER REFERENCES live_sources (id) ON DELETE SET NULL,
    kept_epg_channel_id TEXT,
    created_at          INTEGER NOT NULL,
    UNIQUE (source_id, source_key)
) STRICT;

CREATE INDEX live_source_entries_group ON live_source_entries (source_group_id);

INSERT INTO live_source_entries (source_id, source_key, source_group_id, name, tvg_id, tvg_name, logo_url_enc,
                                 http_user_agent, http_referrer, stream_url_enc, drm, missing_since, created_at)
SELECT c.source_id, c.source_key, g.id, c.name, c.tvg_id, c.tvg_name, c.logo_url_enc,
       c.http_user_agent, c.http_referrer, c.stream_url_enc, c.unplayable IS 'drm', c.missing_since, c.created_at
FROM live_channels AS c
JOIN live_source_groups AS g ON g.source_id = c.source_id AND g.title = coalesce(c.group_title, '');

ALTER TABLE live_channels ADD COLUMN entry_id INTEGER REFERENCES live_source_entries (id) ON DELETE CASCADE;

UPDATE live_channels
SET entry_id = (SELECT e.id FROM live_source_entries AS e
                WHERE e.source_id = live_channels.source_id AND e.source_key = live_channels.source_key);

CREATE UNIQUE INDEX live_channels_entry ON live_channels (entry_id) WHERE entry_id IS NOT NULL;

CREATE TABLE live_groups_new (
    id               INTEGER PRIMARY KEY,
    name             TEXT    NOT NULL COLLATE NOCASE UNIQUE CHECK (length(name) BETWEEN 1 AND 100),
    position         INTEGER NOT NULL,
    hidden           INTEGER NOT NULL DEFAULT 0 CHECK (hidden IN (0, 1)),
    origin_source_id INTEGER REFERENCES live_sources (id) ON DELETE SET NULL,
    created_at       INTEGER NOT NULL
) STRICT;

INSERT INTO live_groups_new (id, name, position, hidden, origin_source_id, created_at)
SELECT g.id, g.name, g.position, g.hidden,
       CASE WHEN g.source_title IS NULL THEN NULL
            ELSE (SELECT min(sg.source_id) FROM live_source_groups AS sg WHERE sg.group_id = g.id) END,
       g.created_at
FROM live_groups AS g;

DROP TABLE live_groups;
ALTER TABLE live_groups_new RENAME TO live_groups;

ALTER TABLE live_sources DROP COLUMN disabled_groups;
ALTER TABLE live_sources ADD COLUMN list_version INTEGER NOT NULL DEFAULT 0;
ALTER TABLE live_sources ADD COLUMN sync_report TEXT CHECK (sync_report IS NULL OR json_valid(sync_report));

COMMIT;
PRAGMA foreign_key_check;
PRAGMA foreign_keys=ON;
