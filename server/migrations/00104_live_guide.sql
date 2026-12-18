-- Live TV («Fernsehen»), package 6 of concept 31 (sections 5.9 and 13): the programme data. A
-- programme source is a live_sources row of the kind guide; both tables go with it.
--
--   * live_epg_channels: the channels of a programme source by their id in the XMLTV data
--     (epg_channel_id) with the display names as a JSON array, for the mapping and its suggestions.
--   * live_programmes: the programmes from 3 hours back to 48 hours ahead, only of channels mapped to
--     an enabled channel; start and stop in UTC as Unix milliseconds. Texts are cut on reading
--     (64 KiB per field, S-06). One row per channel and start: on the same start the last entry wins.
--     A load replaces the programmes of one channel per small transaction (K31-N-07).

-- +goose Up
-- +goose NO TRANSACTION
PRAGMA foreign_keys=OFF;
BEGIN;

CREATE TABLE live_epg_channels (
    source_id      INTEGER NOT NULL REFERENCES live_sources (id) ON DELETE CASCADE,
    epg_channel_id TEXT    NOT NULL CHECK (length(epg_channel_id) BETWEEN 1 AND 256),
    names          TEXT    NOT NULL DEFAULT '[]' CHECK (json_valid(names) AND json_type(names) = 'array'),
    PRIMARY KEY (source_id, epg_channel_id)
) STRICT, WITHOUT ROWID;

CREATE TABLE live_programmes (
    source_id      INTEGER NOT NULL,
    epg_channel_id TEXT    NOT NULL,
    start_ms       INTEGER NOT NULL,
    stop_ms        INTEGER NOT NULL,
    title          TEXT    NOT NULL CHECK (length(title) BETWEEN 1 AND 65536),
    subtitle       TEXT    CHECK (subtitle IS NULL OR length(subtitle) <= 65536),
    description    TEXT    CHECK (description IS NULL OR length(description) <= 65536),
    PRIMARY KEY (source_id, epg_channel_id, start_ms),
    FOREIGN KEY (source_id, epg_channel_id) REFERENCES live_epg_channels (source_id, epg_channel_id) ON DELETE CASCADE,
    CHECK (stop_ms > start_ms)
) STRICT, WITHOUT ROWID;

CREATE INDEX live_programmes_stop ON live_programmes (stop_ms);

COMMIT;
PRAGMA foreign_key_check;
PRAGMA foreign_keys=ON;
