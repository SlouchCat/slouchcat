-- Live TV stage 3 (concept 28, 05 9.5, 07-datenmodell.md 3.1; AK-L-092): the factory value of the
-- checks of resting channels is 24 hours, and the last check of a channel is stored.
--
--   live_config          idle_check_hours from 6 to 24 (Marco, 30 November 2026), only where nobody
--                        ever saved the settings: updated_at is 0 from 00087 on and set by every save.
--                        A value set by hand stays, also 6 and NULL (off). 00096 was applied already,
--                        so it stays as it is, and so does its column DEFAULT of 6: it only ever filled
--                        the one row of live_config (00087), which this migration corrects, and no row
--                        is ever inserted again. So the table needs no rebuild for another DEFAULT.
--   live_channel_checks  the last check of each channel and why it ran. It is written before the
--                        check connects, so a restart neither repeats a check within the interval nor
--                        starts the cap of the checks anew. The primary key is the index of the
--                        foreign key (RD-04, as in 00094); no action, channels are never deleted
--                        (deleted_at).

-- +goose Up
-- +goose NO TRANSACTION
PRAGMA foreign_keys=OFF;
BEGIN;

UPDATE live_config SET idle_check_hours = 24 WHERE idle_check_hours = 6 AND updated_at = 0;

CREATE TABLE live_channel_checks (
    channel_id INTEGER NOT NULL PRIMARY KEY REFERENCES live_channels (id),
    checked_at INTEGER NOT NULL,
    reason     TEXT    NOT NULL CHECK (reason IN ('favorite', 'other', 'schedule'))
) STRICT, WITHOUT ROWID;

COMMIT;
PRAGMA foreign_key_check;
PRAGMA foreign_keys=ON;
