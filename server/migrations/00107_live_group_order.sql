-- Live TV («Fernsehen»), package 12 of concept 31 (plan k31-paket-12, D1): every group holds its own
-- order of channels, and the administrator can hide a group from the viewers.
--
-- live_groups.hidden: 1 hides the group; its channels are off while they are in no group that is
-- shown (D3). Nothing else is written, so showing the group again restores them.
-- live_channel_groups.position: the place of the channel in the group; positions only rise, gaps are
-- allowed, a tie falls back to the channel number, then id. Takeover: per group by number (NULL
-- last), then id, the order zapping in a group followed so far; positions count from 0.

-- +goose Up
-- +goose NO TRANSACTION
PRAGMA foreign_keys=OFF;
BEGIN;

ALTER TABLE live_groups ADD COLUMN hidden INTEGER NOT NULL DEFAULT 0 CHECK (hidden IN (0, 1));

ALTER TABLE live_channel_groups ADD COLUMN position INTEGER NOT NULL DEFAULT 0;

-- The positions go through a table of their own (sqlc does not parse UPDATE ... FROM).
CREATE TABLE live_group_order_takeover (
    channel_id INTEGER NOT NULL,
    group_id   INTEGER NOT NULL,
    position   INTEGER NOT NULL,
    PRIMARY KEY (channel_id, group_id)
) STRICT, WITHOUT ROWID;

INSERT INTO live_group_order_takeover (channel_id, group_id, position)
SELECT cg.channel_id, cg.group_id,
       row_number() OVER (PARTITION BY cg.group_id ORDER BY c.number IS NULL, c.number, c.id) - 1
FROM live_channel_groups AS cg
JOIN live_channels AS c ON c.id = cg.channel_id;

UPDATE live_channel_groups
SET position = (SELECT o.position FROM live_group_order_takeover AS o
                WHERE o.channel_id = live_channel_groups.channel_id AND o.group_id = live_channel_groups.group_id);

DROP TABLE live_group_order_takeover;

DROP INDEX live_channel_groups_group;
CREATE INDEX live_channel_groups_order ON live_channel_groups (group_id, position);

COMMIT;
PRAGMA foreign_key_check;
PRAGMA foreign_keys=ON;
