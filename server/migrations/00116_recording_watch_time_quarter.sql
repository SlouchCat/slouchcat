-- TV recordings («Aufnahmen»), package 8 of concept 32 (section 16): the statistics read the played
-- time of the recordings by period. recording_watch_time is keyed by (profile_id, quarter), so a
-- period over every profile (the watch time of the period and the accounts that played a recording
-- in it, section 16.3) would scan the whole table; this index lets it read only the quarter hours of
-- the period, and with played_ms in it the sum needs no row of the table. It also serves the daily
-- removal of played time older than 400 days (quarter < before).
-- No row changes.

-- +goose Up
-- +goose NO TRANSACTION
PRAGMA foreign_keys=OFF;
BEGIN;

CREATE INDEX recording_watch_time_quarter ON recording_watch_time (quarter, played_ms);

COMMIT;
PRAGMA foreign_key_check;
PRAGMA foreign_keys=ON;
