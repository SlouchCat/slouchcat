-- Live TV, concept 34 (adding channels in guided steps, decision W-2). A new source keeps the draft
-- of its setup until the administrator saves it: live_sources.setup, NULL for a source that is set
-- up. Which channels are in television is decided by the channel lists alone: no group of a source
-- is followed any more, so a sync brings nothing into the offer by itself. The channels in the
-- offer, their groups and every other value stay as they are.

-- +goose Up
-- +goose NO TRANSACTION
PRAGMA foreign_keys=OFF;
BEGIN;

ALTER TABLE live_sources ADD COLUMN setup TEXT CHECK (setup IS NULL OR json_valid(setup));

UPDATE live_source_groups SET chosen = 0 WHERE chosen <> 0;

COMMIT;
PRAGMA foreign_key_check;
PRAGMA foreign_keys=ON;
