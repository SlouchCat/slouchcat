-- Live TV stage 3 "Empfang und Umschalten" (concept 28, 07-datenmodell.md 3.1, 3.2, 3.3, 3.4 and
-- 11.2; 04 6.1 to 6.3, 8.5 and 14; 18 4.5): reception strategies, named schedules with their
-- windows, preloading and the checks of idle channels. Times are Unix milliseconds (UTC).
--
--   live_reception_schedules  a named schedule (LA-09 "Zeitplaene") in its own IANA time zone; the
--                             service fills in the server zone when none is given.
--   live_reception_windows    the windows of a schedule: weekdays as bits (bit 0 = Monday), start and
--                             end as minute of the day; an end before the start ends on the next
--                             day, 1440 is midnight. Deleting a schedule takes its windows along.
--   live_channels             strategy NULL is "Standard" (the default of live_config); a value is an
--                             exception of this channel. schedule_id is set exactly with 'scheduled'.
--   live_sources              preload_enabled: "Vorladen fuer Sender dieser Quelle" (E-28-02 (b)),
--                             off for every source, old and new (E-28-29 (b)). Only a switch, no
--                             number per source (CLAUDE.md rule 11).
--   live_config               default_strategy and default_schedule_id (the same rule as on the
--                             channel), preload_global (stage 3 interpretation Z-1: off means no
--                             preload and no "automatisch"), preload_per_direction (0 to 2),
--                             preload_max (0 to 16), automatic_keep (0 to 10), automatic_favorites,
--                             idle_check_hours (6 or 24, NULL is off) and idle_check_others (the
--                             other idle channels once a night, off by default, interpretation Z-7).
--
-- A schedule in use cannot be deleted without the step of the service: the foreign keys of
-- live_channels.schedule_id and live_config.default_schedule_id have no action, so the service sets
-- the channels back to "Standard" in the same transaction (07 3.4) and a default schedule answers
-- 409. A table CHECK cannot be added with ALTER, so the rule over two columns sits on the last
-- column (07 11.2, pattern 00067); IS instead of = keeps it true for NULL (RD-22). No rebuild of
-- live_channels, so the view live_visible_channels stays as it is (stage 3 interpretation Z-2,
-- 07 11.2). Every child column of a foreign key leads an index without a condition on another
-- column (RD-04); live_config is the one-row exception.

-- +goose Up
-- +goose NO TRANSACTION
PRAGMA foreign_keys=OFF;
BEGIN;

CREATE TABLE live_reception_schedules (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    name       TEXT    NOT NULL UNIQUE CHECK (length(name) BETWEEN 1 AND 100),
    -- IANA name, checked by the service
    tz         TEXT    NOT NULL CHECK (length(tz) BETWEEN 1 AND 64),
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
) STRICT;

CREATE TABLE live_reception_windows (
    id           INTEGER PRIMARY KEY,
    schedule_id  INTEGER NOT NULL REFERENCES live_reception_schedules (id) ON DELETE CASCADE,
    weekdays     INTEGER NOT NULL CHECK (weekdays BETWEEN 1 AND 127),
    start_minute INTEGER NOT NULL CHECK (start_minute BETWEEN 0 AND 1439),
    -- end_minute < start_minute: ends on the next day
    end_minute   INTEGER NOT NULL CHECK (end_minute BETWEEN 1 AND 1440 AND end_minute <> start_minute)
) STRICT;
CREATE INDEX live_reception_windows_schedule ON live_reception_windows (schedule_id);

ALTER TABLE live_channels ADD COLUMN strategy TEXT
    CHECK (strategy IS NULL OR strategy IN ('on_demand', 'permanent', 'automatic', 'scheduled'));
ALTER TABLE live_channels ADD COLUMN schedule_id INTEGER REFERENCES live_reception_schedules (id)
    CHECK ((strategy IS 'scheduled') = (schedule_id IS NOT NULL));
-- LA-09 "Ausnahmen je Sender" and the start of the permanent channels
CREATE INDEX live_channels_strategy ON live_channels (strategy) WHERE strategy IS NOT NULL;
-- foreign key (RD-04); "3 Sender nutzen <Abends>"
CREATE INDEX live_channels_schedule ON live_channels (schedule_id) WHERE schedule_id IS NOT NULL;

ALTER TABLE live_sources ADD COLUMN preload_enabled INTEGER NOT NULL DEFAULT 0 CHECK (preload_enabled IN (0, 1));

ALTER TABLE live_config ADD COLUMN default_strategy TEXT NOT NULL DEFAULT 'on_demand'
    CHECK (default_strategy IN ('on_demand', 'permanent', 'automatic', 'scheduled'));
ALTER TABLE live_config ADD COLUMN default_schedule_id INTEGER REFERENCES live_reception_schedules (id)
    CHECK ((default_strategy IS 'scheduled') = (default_schedule_id IS NOT NULL));
ALTER TABLE live_config ADD COLUMN preload_global INTEGER NOT NULL DEFAULT 1 CHECK (preload_global IN (0, 1));
ALTER TABLE live_config ADD COLUMN preload_per_direction INTEGER NOT NULL DEFAULT 1
    CHECK (preload_per_direction BETWEEN 0 AND 2);
ALTER TABLE live_config ADD COLUMN preload_max INTEGER NOT NULL DEFAULT 4 CHECK (preload_max BETWEEN 0 AND 16);
ALTER TABLE live_config ADD COLUMN automatic_keep INTEGER NOT NULL DEFAULT 3 CHECK (automatic_keep BETWEEN 0 AND 10);
ALTER TABLE live_config ADD COLUMN automatic_favorites INTEGER NOT NULL DEFAULT 1 CHECK (automatic_favorites IN (0, 1));
-- NULL: no checks of idle channels
ALTER TABLE live_config ADD COLUMN idle_check_hours INTEGER DEFAULT 6
    CHECK (idle_check_hours IS NULL OR idle_check_hours IN (6, 24));
ALTER TABLE live_config ADD COLUMN idle_check_others INTEGER NOT NULL DEFAULT 0 CHECK (idle_check_others IN (0, 1));

COMMIT;
PRAGMA foreign_key_check;
PRAGMA foreign_keys=ON;
