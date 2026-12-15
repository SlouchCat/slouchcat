-- Live TV («Fernsehen»), package 10 of concept 31 (plan k31-paket-10, D1 and D2): channel groups as a
-- managed list. A group has a name (unique without case), a position in the administrator's order and
-- the source group it collects new channels from (source_title, NULL for a group the administrator
-- made). A channel may be in several groups, a group holds no order of its own (the ring follows the
-- channel number, D6). live_channels.group_title stays as the value from the source (D3).
--
-- Takeover (D2): one group per distinct group_title (NULL gives none), name = source_title =
-- group_title, every channel in its group. Values that differ only in ASCII case fall together
-- (COLLATE NOCASE): the first by the order below gives the name. The position follows the order the
-- viewers' group choice had (the groups in the order of their smallest channel number in the viewers'
-- list, which holds the enabled channels that are not missing, by number, then id); groups with only
-- channels outside that list follow in the same order. Positions count from 0.

-- +goose Up
-- +goose NO TRANSACTION
PRAGMA foreign_keys=OFF;
BEGIN;

CREATE TABLE live_groups (
    id           INTEGER PRIMARY KEY,
    name         TEXT    NOT NULL COLLATE NOCASE UNIQUE CHECK (length(name) BETWEEN 1 AND 100),
    position     INTEGER NOT NULL,
    source_title TEXT    COLLATE NOCASE UNIQUE CHECK (source_title IS NULL OR length(source_title) BETWEEN 1 AND 100),
    created_at   INTEGER NOT NULL
) STRICT;

CREATE TABLE live_channel_groups (
    channel_id INTEGER NOT NULL REFERENCES live_channels (id) ON DELETE CASCADE,
    group_id   INTEGER NOT NULL REFERENCES live_groups (id) ON DELETE CASCADE,
    PRIMARY KEY (channel_id, group_id)
) STRICT, WITHOUT ROWID;

CREATE INDEX live_channel_groups_group ON live_channel_groups (group_id);

INSERT INTO live_groups (name, position, source_title, created_at)
SELECT group_title, row_number() OVER (ORDER BY ord) - 1, group_title, CAST(unixepoch('subsec') * 1000 AS INTEGER)
FROM (
    SELECT group_title, ord, row_number() OVER (PARTITION BY group_title COLLATE NOCASE ORDER BY ord) AS nth
    FROM (
        SELECT group_title,
               row_number() OVER (ORDER BY (enabled = 1 AND missing_since IS NULL) DESC, number IS NULL, number, id) AS ord
        FROM live_channels
        WHERE group_title IS NOT NULL
    )
)
WHERE nth = 1
ORDER BY ord;

INSERT INTO live_channel_groups (channel_id, group_id)
SELECT c.id, g.id
FROM live_channels AS c
JOIN live_groups AS g ON g.source_title = c.group_title COLLATE NOCASE;

COMMIT;
PRAGMA foreign_key_check;
PRAGMA foreign_keys=ON;
