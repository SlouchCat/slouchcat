-- TV recordings («Aufnahmen»), package 3b part 1 of concept 32 (sections 7, 8, 9, 12 and 17.2): the
-- table of the recordings and the view that says which profile sees which recording. Times are Unix
-- milliseconds in UTC. Package recording is the only reader and writer (store/recordingq).
--
-- recordings: one row per recording in every state (K32-T-21). A recording that was cancelled
-- without data has no row (it is removed at once); the only exception is the marker of a series
-- rule (cancelled_marker, part 2).
--
--   * public_id: the id for the outside and the key of the recording's folder, a ULID (K32-S-03,
--     section 13); never the row id.
--   * account_id, profile_id: the account it belongs to and the profile that ordered it. The rows go
--     with the account; a profile that goes leaves the column empty, and then only the primary
--     profile changes the recording (section 9.2; part 2 hands such rows over before the delete).
--   * rule_id: the series rule a recording comes from (recording_rules.id, the table of part 2). A
--     plain number without a foreign key, because that table does not exist yet: part 2 creates it,
--     empties the column when a rule goes (in its delete or with a trigger) and adds the unique index
--     per rule and programme start. None of that needs this table rebuilt.
--   * kind: single (a programme of the guide), instant (the button in the player) or series (a rule).
--   * sandbox_origin: 1 when the recording was ordered in sandbox mode (K32-S-17). The server runs
--     only what was ordered in the mode it runs in.
--   * store_id, rel_path: the store the recording was written into (set when it begins) and its
--     folder relative to the recording folder (set by the writer).
--   * channel_id with channel_name, channel_number, home_only: the channel and a copy of its name,
--     its number and the switch «Nur im Heimnetz» of its source at the order (section 9.5). The
--     reference empties when the channel goes, the copy stays.
--   * epg_source_id, epg_channel_id: the programme channel the programme was found in, as a fallback
--     for part 2 when the channel has no mapping any more (section 7.4).
--   * programme_start to year: the recording's own copy of its programme (K32-T-27); empty for an
--     instant recording of a channel without a programme. series_key is the group of part 2
--     (K32-T-55); the episode keys of section 7.7 are season and episode, episode_id and subtitle.
--   * air_start, air_end: the broadcast time the missing time is measured against (K32-T-20): the
--     programme, or for an instant recording the time from the order to the end.
--   * window_start, window_end: the recording window (K32-T-22), at most 12 hours (K32-T-54).
--   * state, reason: the seven states of section 7.1; every waiting recording and every end state
--     but completed carries a reason.
--   * cancelled_marker, programme_lost: the marker «abgesagt» of a series rule and the hint
--     «Sendung nicht mehr gefunden» (part 2).
--   * started_at, ended_at, bytes, duration_ms, seams, missing_ms, whole_programme: what the writer
--     and the end of a recording fill (sections 6.4 and 7.1).
--   * probe: what the playback learned of the file, JSON without a file name (K32-S-11).
--   * file_missing, deleting: the file is gone (section 6.6), the recording is being deleted.
--   * age_rating: the minimum age from the metadata match (section 9.3), 0 to 18; empty means
--     unknown, which counts as 18.
--
-- Unique (K32-T-30): per account, channel and programme start at most one recording that is planned,
-- waiting or running; for instant recordings without a programme a condition of its own, because an
-- empty programme start would always count as different. Both hold per origin (sandbox_origin,
-- section 17.2): on a copy a row of production never runs, so an order of the running mode stands
-- beside it.
--
-- visible_recordings: the one place of the visibility rule (K32-S-05, K32-S-06, K32-S-09), after the
-- model of visible_items. A profile sees a recording of its own account when account and profile
-- have the TV right, the recording is not being deleted, is no marker, and its age rating lies
-- within the lower limit of profile and account; an unknown rating counts as 18.

-- +goose Up
-- +goose NO TRANSACTION
PRAGMA foreign_keys=OFF;
BEGIN;

CREATE TABLE recordings (
    id               INTEGER PRIMARY KEY,
    public_id        TEXT    NOT NULL UNIQUE CHECK (length(public_id) = 26),
    account_id       INTEGER NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
    profile_id       INTEGER REFERENCES profiles (id) ON DELETE SET NULL,
    rule_id          INTEGER CHECK (rule_id IS NULL OR rule_id > 0),
    kind             TEXT    NOT NULL CHECK (kind IN ('single', 'instant', 'series')),
    sandbox_origin   INTEGER NOT NULL CHECK (sandbox_origin IN (0, 1)),
    store_id         TEXT    CHECK (store_id IS NULL OR length(store_id) = 26),
    rel_path         TEXT    CHECK (rel_path IS NULL OR length(rel_path) BETWEEN 1 AND 255),
    channel_id       INTEGER REFERENCES live_channels (id) ON DELETE SET NULL,
    channel_name     TEXT    NOT NULL CHECK (length(channel_name) BETWEEN 1 AND 100),
    channel_number   INTEGER CHECK (channel_number IS NULL OR channel_number BETWEEN 1 AND 99999),
    home_only        INTEGER NOT NULL CHECK (home_only IN (0, 1)),
    epg_source_id    INTEGER,
    epg_channel_id   TEXT,
    programme_start  INTEGER,
    programme_end    INTEGER,
    title            TEXT    CHECK (title IS NULL OR length(title) BETWEEN 1 AND 65536),
    subtitle         TEXT    CHECK (subtitle IS NULL OR length(subtitle) <= 65536),
    description      TEXT    CHECK (description IS NULL OR length(description) <= 65536),
    season           INTEGER CHECK (season IS NULL OR season BETWEEN 1 AND 9999),
    episode          INTEGER CHECK (episode IS NULL OR episode BETWEEN 1 AND 99999),
    episode_id       TEXT    CHECK (episode_id IS NULL OR length(episode_id) BETWEEN 1 AND 128),
    series_id        TEXT    CHECK (series_id IS NULL OR length(series_id) BETWEEN 1 AND 128),
    categories       TEXT    CHECK (categories IS NULL OR (json_valid(categories) AND json_type(categories) = 'array')),
    year             INTEGER CHECK (year IS NULL OR year BETWEEN 1000 AND 9999),
    series_key       TEXT    CHECK (series_key IS NULL OR length(series_key) BETWEEN 1 AND 65536),
    air_start        INTEGER NOT NULL,
    air_end          INTEGER NOT NULL,
    window_start     INTEGER NOT NULL,
    window_end       INTEGER NOT NULL,
    state            TEXT    NOT NULL CHECK (state IN ('planned', 'waiting', 'recording', 'completed', 'incomplete', 'failed', 'cancelled')),
    reason           TEXT    CHECK (reason IS NULL OR reason IN ('stopped_by_user', 'sandbox', 'no_right', 'channel_gone',
                         'source_refused', 'disk_full', 'write_error', 'storage_unavailable', 'quota', 'no_slot', 'missed',
                         'source_failed', 'gap', 'late_start')),
    cancelled_marker INTEGER NOT NULL DEFAULT 0 CHECK (cancelled_marker IN (0, 1)),
    programme_lost   INTEGER NOT NULL DEFAULT 0 CHECK (programme_lost IN (0, 1)),
    started_at       INTEGER,
    ended_at         INTEGER,
    bytes            INTEGER NOT NULL DEFAULT 0 CHECK (bytes >= 0),
    duration_ms      INTEGER NOT NULL DEFAULT 0 CHECK (duration_ms >= 0),
    seams            INTEGER NOT NULL DEFAULT 0 CHECK (seams >= 0),
    missing_ms       INTEGER NOT NULL DEFAULT 0 CHECK (missing_ms >= 0),
    whole_programme  INTEGER NOT NULL DEFAULT 0 CHECK (whole_programme IN (0, 1)),
    probe            TEXT    CHECK (probe IS NULL OR json_valid(probe)),
    file_missing     INTEGER NOT NULL DEFAULT 0 CHECK (file_missing IN (0, 1)),
    deleting         INTEGER NOT NULL DEFAULT 0 CHECK (deleting IN (0, 1)),
    age_rating       INTEGER CHECK (age_rating IS NULL OR age_rating BETWEEN 0 AND 18),
    created_at       INTEGER NOT NULL,
    updated_at       INTEGER NOT NULL,
    CHECK (air_end > air_start),
    CHECK (window_end > window_start AND window_end - window_start <= 43200000),
    CHECK ((programme_start IS NULL) = (programme_end IS NULL)),
    CHECK (programme_start IS NULL OR programme_end > programme_start),
    CHECK (programme_start IS NOT NULL OR kind = 'instant'),
    CHECK (state NOT IN ('waiting', 'incomplete', 'failed', 'cancelled') OR reason IS NOT NULL)
) STRICT;

CREATE UNIQUE INDEX recordings_one_per_programme ON recordings (account_id, sandbox_origin, channel_id, programme_start)
    WHERE programme_start IS NOT NULL AND state IN ('planned', 'waiting', 'recording');

CREATE UNIQUE INDEX recordings_one_instant ON recordings (account_id, sandbox_origin, channel_id)
    WHERE programme_start IS NULL AND state IN ('waiting', 'recording');

-- The planner: what is planned, waiting or running, by the start of its window.
CREATE INDEX recordings_active ON recordings (state, window_start)
    WHERE state IN ('planned', 'waiting', 'recording');

-- The lists and the usage of an account.
CREATE INDEX recordings_account ON recordings (account_id, state, air_start);

-- The child side of the two references that empty (a channel or a profile goes).
CREATE INDEX recordings_channel ON recordings (channel_id);
CREATE INDEX recordings_profile ON recordings (profile_id);

CREATE VIEW visible_recordings AS
SELECT p.id AS profile_id, r.id AS recording_id
FROM profiles AS p
JOIN accounts AS a ON a.id = p.account_id AND a.live_tv = 1
JOIN recordings AS r
  ON r.account_id = a.id
 AND r.deleting = 0
 AND r.cancelled_marker = 0
 AND COALESCE(r.age_rating, 18) <= min(p.max_rating, a.max_rating)
WHERE p.live_tv = 1;

COMMIT;
PRAGMA foreign_key_check;
PRAGMA foreign_keys=ON;
