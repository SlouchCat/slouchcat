-- Live TV stage 4 "Persoenliches Timeshift" (concept 28, 07-datenmodell.md 3.1, 3.11 and 4; 04 10.10
-- and 14.6; 10-timeshift.md 9 and 10; 18 4.7). Only the personal buffer of one tune of one profile:
-- no shared buffer, no archive, no catch-up (CLAUDE.md rule 11).
--
--   can_live_timeshift  the switch "Timeshift" on accounts (set by the administrator), profiles (set
--                       by the primary profile) and invitations (passed on to the new account). Each
--                       switch is stored on its own; effective is live_tv AND account AND profile
--                       (07 4.2), evaluated by the service, not here. Factory setting with the same
--                       function as "Live-TV" in 00089 (07 3.11, E-28-09 (a), RD-05, interpretation
--                       Z-4): accounts with the role admin on, a profile on only when neither it nor
--                       its account has an age limit, invitations off. No trigger ties the switch to
--                       max_rating; a new profile gets its value from the service.
--   live_config         timeshift_max_minutes (60 by default, 15/30/60/120/240) and
--                       timeshift_cap_bytes: NULL is the factory cap, computed once when the location
--                       is set up and stored in live_storage.cap_bytes of the row timeshift (W-7).
--   live_storage        the storage locations (T-25): one active row per role. The CHECK knows
--                       timeshift and recordings (W-6, no rebuild in stage 5); stage 4 writes only
--                       timeshift, the contract knows only timeshift. No role for the start buffer:
--                       it lives in memory (E-28-10 (b)). The server creates the row timeshift with
--                       <cache>/live/timeshift on its first start, not this migration. The minimum
--                       reserve is the larger of reserve_bytes and reserve_pct of the volume. Only a
--                       recordings location may be read_only (E-28-51 (A)). No foreign key, so no
--                       index for RD-04.
--   live_storage_cleanup  earlier locations of timeshift, only for the clean-up (T-10, LTV-019.19):
--                       after a move running buffers stay at the old folder until they end (15 3.16),
--                       and after a crash only this row still knows it. Written with the move in one
--                       transaction, gone once the folder was checked and holds nothing of its own.
--                       It is no location: never written to, never shown, no choice, no contract, and
--                       never a recordings location. id is the id the row had in live_storage.

-- +goose Up
-- +goose NO TRANSACTION
PRAGMA foreign_keys=OFF;
BEGIN;

ALTER TABLE accounts    ADD COLUMN can_live_timeshift INTEGER NOT NULL DEFAULT 0 CHECK (can_live_timeshift IN (0, 1));
ALTER TABLE profiles    ADD COLUMN can_live_timeshift INTEGER NOT NULL DEFAULT 0 CHECK (can_live_timeshift IN (0, 1));
ALTER TABLE invitations ADD COLUMN can_live_timeshift INTEGER NOT NULL DEFAULT 0 CHECK (can_live_timeshift IN (0, 1));

UPDATE accounts SET can_live_timeshift = 1 WHERE role = 'admin';

UPDATE profiles SET can_live_timeshift = 1
WHERE (SELECT min(profiles.max_rating, a.max_rating) FROM accounts AS a WHERE a.id = profiles.account_id) >= 18;

ALTER TABLE live_config ADD COLUMN timeshift_max_minutes INTEGER NOT NULL DEFAULT 60
    CHECK (timeshift_max_minutes IN (15, 30, 60, 120, 240));
-- NULL: the factory cap of the location (live_storage.cap_bytes of the row timeshift)
ALTER TABLE live_config ADD COLUMN timeshift_cap_bytes INTEGER
    CHECK (timeshift_cap_bytes IS NULL OR timeshift_cap_bytes > 0);

CREATE TABLE live_storage (
    id            INTEGER PRIMARY KEY,
    role          TEXT    NOT NULL CHECK (role IN ('timeshift', 'recordings')),
    status        TEXT    NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'read_only')),
    path          TEXT    NOT NULL CHECK (path GLOB '/*' AND length(path) <= 1024),
    -- content of the marker file (ULID)
    marker_id     TEXT    NOT NULL CHECK (length(marker_id) = 26),
    -- detected when the location is set up
    fs_type       TEXT    NOT NULL CHECK (length(fs_type) BETWEEN 1 AND 64),
    -- device number, against writing into an empty mount point
    device_no     INTEGER,
    reserve_bytes INTEGER NOT NULL CHECK (reserve_bytes >= 0),
    reserve_pct   INTEGER CHECK (reserve_pct IS NULL OR reserve_pct BETWEEN 0 AND 50),
    -- timeshift: the factory cap over all buffers (W-7); recordings: "insgesamt hoechstens"
    cap_bytes     INTEGER CHECK (cap_bytes IS NULL OR cap_bytes > 0),
    health        TEXT    NOT NULL DEFAULT 'ready'
                  CHECK (health IN ('ready', 'low', 'full', 'missing', 'unwritable')),
    health_since  INTEGER NOT NULL,
    checked_at    INTEGER NOT NULL,
    created_at    INTEGER NOT NULL,
    CHECK (status = 'active' OR role = 'recordings')
) STRICT;
CREATE UNIQUE INDEX live_storage_active ON live_storage (role) WHERE status = 'active';

CREATE TABLE live_storage_cleanup (
    id        INTEGER PRIMARY KEY,
    path      TEXT    NOT NULL CHECK (path GLOB '/*' AND length(path) <= 1024),
    marker_id TEXT    NOT NULL CHECK (length(marker_id) = 26),
    fs_type   TEXT    NOT NULL CHECK (length(fs_type) BETWEEN 1 AND 64),
    device_no INTEGER,
    -- when another location came into use
    left_at   INTEGER NOT NULL,
    -- a folder set up again has another marker and is another location
    UNIQUE (path, marker_id)
) STRICT;

COMMIT;
PRAGMA foreign_key_check;
PRAGMA foreign_keys=ON;
