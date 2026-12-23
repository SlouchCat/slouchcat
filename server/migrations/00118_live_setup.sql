-- Live TV, concept 34 (adding channels in guided steps, decision W-2). A new source keeps the draft
-- of its setup until the administrator saves it: live_sources.setup, NULL for a source that is set
-- up. Which channels are in television is decided by the channel lists alone: no group of a source
-- is followed any more, so a sync brings nothing into the offer by itself. The channels in the
-- offer, their groups and every other value stay as they are.
--
-- live_sources.setup_revision counts the savings of the draft, so a browser with an older one does not
-- replace it.
--
-- live_source_entries.former_channel_id is the channel that stood for this entry before its quality was
-- switched, for a browser that still names the old entry. NULL again once the entry has a channel itself.
--
-- live_grants.exact: a path that ends in '/' is that address itself (1, the yes to read an address in the
-- home network) or, as every row so far, the folder of the segments of an HLS playlist (0).
--
-- live_source_ids holds the highest id a source ever had. SQLite hands the id of a deleted last row out
-- again, so a browser that still shows the draft of a deleted source would discard or overwrite that of
-- another one. The queries that insert a source take last + 1, the trigger keeps the counter for every
-- insert. AUTOINCREMENT would need live_sources rebuilt; a later rebuild has to make the trigger again.

-- +goose Up
-- +goose NO TRANSACTION
PRAGMA foreign_keys=OFF;
BEGIN;

ALTER TABLE live_sources ADD COLUMN setup TEXT CHECK (setup IS NULL OR json_valid(setup));
ALTER TABLE live_sources ADD COLUMN setup_revision INTEGER NOT NULL DEFAULT 0;

ALTER TABLE live_source_entries ADD COLUMN former_channel_id INTEGER REFERENCES live_channels (id) ON DELETE SET NULL;
CREATE INDEX live_source_entries_former_channel ON live_source_entries (former_channel_id) WHERE former_channel_id IS NOT NULL;

ALTER TABLE live_grants ADD COLUMN exact INTEGER NOT NULL DEFAULT 0 CHECK (exact IN (0, 1));

CREATE TABLE live_source_ids (
    one  INTEGER PRIMARY KEY CHECK (one = 1),
    last INTEGER NOT NULL
) STRICT;

INSERT INTO live_source_ids (one, last) SELECT 1, coalesce(max(id), 0) FROM live_sources;

-- +goose StatementBegin
CREATE TRIGGER live_sources_id_used AFTER INSERT ON live_sources
BEGIN
    UPDATE live_source_ids SET last = NEW.id WHERE last < NEW.id;
END;
-- +goose StatementEnd

UPDATE live_source_groups SET chosen = 0 WHERE chosen <> 0;

COMMIT;
PRAGMA foreign_key_check;
PRAGMA foreign_keys=ON;
