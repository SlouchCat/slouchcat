-- The playback of the TV recordings, package 5b of concept 32 (sections 11.5 and 12): the progress of a
-- profile in a recording and the played time per quarter hour. Times are Unix milliseconds in UTC.
-- Package recording is the only reader and writer (store/recordingq); the two sums of the daily
-- limit (queries/app/progress.sql, SumPlayedMs and SumPlayedMsByQuarterHour) read
-- recording_watch_time as their fourth source. The sessions of the playback live in memory only.
--
-- recording_progress: per profile and recording the last position and the duration at that time,
-- with the two marks of the library (K32-T-49, queries/app/progress.sql, concept 20 section 6.3):
-- completed, at or beyond 90 % of the duration of a recording with an end state by the newest
-- report (a later report below reopens it for «Weiterschauen»), and watched_at, when it was last
-- finished, which stays (the check mark «gesehen»; NULL when it never was). Gone with the profile
-- or the recording (ON DELETE CASCADE); a recording handed over to the main profile keeps the
-- progress of the profiles that still exist.
--
-- recording_watch_time: per profile and quarter hour (ms / 900000) the played time of recordings,
-- at most 900000 ms (K32-T-50, like live_watch_time). Gone with the profile; the upkeep of package
-- recording removes quarters older than 400 days. The sum per recording lives in
-- recording_history.played_ms (section 16.2), written in the same transaction.

-- +goose Up
-- +goose NO TRANSACTION
PRAGMA foreign_keys=OFF;
BEGIN;

CREATE TABLE recording_progress (
    profile_id   INTEGER NOT NULL REFERENCES profiles (id) ON DELETE CASCADE,
    recording_id INTEGER NOT NULL REFERENCES recordings (id) ON DELETE CASCADE,
    position_ms  INTEGER NOT NULL CHECK (position_ms >= 0),
    duration_ms  INTEGER NOT NULL CHECK (duration_ms >= 0),
    completed    INTEGER NOT NULL DEFAULT 0 CHECK (completed IN (0, 1)),
    watched_at   INTEGER,
    updated_at   INTEGER NOT NULL,
    PRIMARY KEY (profile_id, recording_id)
) STRICT, WITHOUT ROWID;

-- The deletion of a recording removes its progress rows.
CREATE INDEX recording_progress_recording ON recording_progress (recording_id);

CREATE TABLE recording_watch_time (
    profile_id INTEGER NOT NULL REFERENCES profiles (id) ON DELETE CASCADE,
    quarter    INTEGER NOT NULL,
    played_ms  INTEGER NOT NULL CHECK (played_ms BETWEEN 0 AND 900000),
    PRIMARY KEY (profile_id, quarter)
) STRICT, WITHOUT ROWID;

COMMIT;
PRAGMA foreign_key_check;
PRAGMA foreign_keys=ON;
