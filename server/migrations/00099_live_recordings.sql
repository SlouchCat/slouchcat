-- Live TV stage 5 "Aufnahmen" (concept 28, 07-datenmodell.md 3.1, 3.8, 3.9, 3.11, 4 and 11.2;
-- 11-dvr.md; 18 4.8). Private recordings of one profile on the location "recordings", charged to the
-- quota of its account. No rules and nothing else of stage 6 (no rule_id, no rule_key, no
-- live_recording_rules), no import into the library, no shared archive (CLAUDE.md rule 11).
--
--   live_recordings       appointment and recording in one row (11 2.1). The closed lists are complete
--                         (07 1.4, interpretation Z-1): kind knows rule and cancel_reason knows
--                         skipped and merged, so stage 6 needs no rebuild; the service writes rule and
--                         skipped only from stage 6 on. The table CHECK (kind = 'rule') =
--                         (rule_key IS NOT NULL) comes with rule_key in stage 6 as a column CHECK
--                         (07 11.2). profile_id and account_id are emptied only after the row went to
--                         deleting (07 10.1). owner_age_limited is set by the service when the row is
--                         created (07 4.4). rev grows with every change (RD-15).
--   live_recording_parts  the parts of a recording; the path follows from the location, the id of the
--                         recording and seq (11 5.2, 10.2). storage_id without cascade: a location
--                         with parts cannot be deleted.
--   live_recording_gaps   gaps with time and reason (11 5.5, 07 3.9).
--   can_live_record       the switch "Aufnahmen" on accounts, profiles and invitations. Each switch is
--                         stored on its own; effective is live_tv AND account AND profile (07 4.2),
--                         evaluated by the service. Factory setting with the same function as
--                         "Live-TV" in 00089 and "Timeshift" in 00098 (07 3.11, E-28-09 (a), RD-05):
--                         accounts with the role admin on, a profile on only when neither it nor its
--                         account has an age limit, invitations off. No trigger ties it to max_rating.
--   live_quota_bytes      quota of an account and of an invitation; NULL is
--                         live_config.default_quota_bytes (E-28-39).
--   live_sessions         recording_id: the recording a session plays (kind = 'recording'); SET NULL so
--                         the session row outlives the purge of its recording. ended_by keeps its list:
--                         the end by deleting the recording and by a replaced PIN is 'revoked'
--                         (interpretation Z-22, 07 10.5).
--   live_config           the recording settings (11 1, 3.3, 8.3; 15 LA-14) with the CHECKs of 07 3.1;
--                         dvr_max_concurrent NULL is "no limit" (E-28-49 (B)), dvr_retention_suggestion
--                         NULL is "until I delete" (E-28-47 (a)), default_quota_bytes 20 GB (E-28-39).
--   live_storage          no row: there is no factory location for recordings until the administrator
--                         chooses one (interpretation Z-3). The roles are known since 00098.

-- +goose Up
-- +goose NO TRANSACTION
PRAGMA foreign_keys=OFF;
BEGIN;

CREATE TABLE live_recordings (
    id                    TEXT    PRIMARY KEY CHECK (length(id) = 26),
    kind                  TEXT    NOT NULL CHECK (kind IN ('instant', 'single', 'manual', 'rule')),
    -- empty only while deleting
    profile_id            INTEGER REFERENCES profiles (id) ON DELETE SET NULL,
    account_id            INTEGER REFERENCES accounts (id) ON DELETE SET NULL,
    -- E-28-07 part A (b), set when created
    owner_age_limited     INTEGER NOT NULL CHECK (owner_age_limited IN (0, 1)),
    channel_id            INTEGER REFERENCES live_channels (id),
    -- copies when created
    channel_name          TEXT    NOT NULL,
    channel_number        INTEGER,
    -- every change +1 (RD-15)
    rev                   INTEGER NOT NULL DEFAULT 0 CHECK (rev >= 0),
    core_start            INTEGER NOT NULL,
    -- NULL: "until I stop"
    core_end              INTEGER,
    -- hard limit of an open instant recording
    max_end               INTEGER,
    pre_minutes           INTEGER NOT NULL CHECK (pre_minutes BETWEEN 0 AND 30),
    post_minutes          INTEGER NOT NULL CHECK (post_minutes BETWEEN 0 AND 60),
    -- before the last adjustment to the EPG (LS-11)
    prev_core_start       INTEGER,
    adjusted_at           INTEGER,
    -- copy of the programme (DR-20)
    title                 TEXT    NOT NULL CHECK (length(title) BETWEEN 1 AND 500),
    subtitle              TEXT,
    description           TEXT    CHECK (description IS NULL OR length(description) <= 4000),
    categories            TEXT,
    year                  INTEGER,
    -- epg_images.url_sha256 (RD-24)
    image_key             TEXT    CHECK (image_key IS NULL OR length(image_key) = 64),
    -- programme reference (column group P, 07 3.10); empty for instant without EPG and for manual
    epg_source_id         INTEGER,
    epg_xmltv_id          TEXT,
    prog_start_utc        INTEGER,
    prog_stop_utc         INTEGER,
    prog_title            TEXT,
    prog_title_norm       TEXT,
    prog_subtitle         TEXT,
    prog_episode_ns       TEXT,
    prog_episode_onscreen TEXT,
    prog_ext_id           TEXT,
    prog_match_state      TEXT    CHECK (prog_match_state IS NULL
                                         OR prog_match_state IN ('exact', 'moved_auto', 'ambiguous', 'missing')),
    -- state (11 3.6)
    state                 TEXT    NOT NULL CHECK (state IN ('scheduled', 'suspended', 'waiting', 'recording',
                                                            'recording_gap', 'completed', 'incomplete', 'failed',
                                                            'cancelled', 'deleting')),
    -- source_rejected: the source refuses another connection (04 5.3, F-5)
    fail_reason           TEXT    CHECK (fail_reason IS NULL OR fail_reason IN (
                                      'quota_full', 'server_busy', 'channel_unavailable', 'source_unreachable',
                                      'source_rejected', 'source_encrypted', 'storage_full', 'storage_missing',
                                      'server_not_running')),
    cancel_reason         TEXT    CHECK (cancel_reason IS NULL OR cancel_reason IN (
                                      'profile', 'right_revoked', 'channel_deleted', 'skipped', 'merged')),
    -- bits K-1 to K-6 (11 4.1)
    conflicts             INTEGER NOT NULL DEFAULT 0 CHECK (conflicts BETWEEN 0 AND 63),
    acked_warnings        INTEGER NOT NULL DEFAULT 0 CHECK (acked_warnings BETWEEN 0 AND 255),
    expected_bytes        INTEGER CHECK (expected_bytes IS NULL OR expected_bytes >= 0),
    -- sum of the secured sizes of the parts
    bytes                 INTEGER NOT NULL DEFAULT 0 CHECK (bytes >= 0),
    -- after the recovery
    files_missing         INTEGER NOT NULL DEFAULT 0 CHECK (files_missing IN (0, 1)),
    -- retention (E-4, 11 8.2); NULL: "until I delete"
    retention_days        INTEGER CHECK (retention_days IS NULL OR retention_days IN (7, 14, 30, 90)),
    keep                  INTEGER NOT NULL DEFAULT 0 CHECK (keep IN (0, 1)),
    -- progress of the owning profile (DR-21, 11 6.3)
    position_ms           INTEGER CHECK (position_ms IS NULL OR position_ms >= 0),
    watched               INTEGER NOT NULL DEFAULT 0 CHECK (watched IN (0, 1)),
    played_at             INTEGER,
    created_at            INTEGER NOT NULL,
    updated_at            INTEGER NOT NULL,
    started_at            INTEGER,
    ended_at              INTEGER,
    CHECK (state <> 'failed' OR fail_reason IS NOT NULL),
    CHECK (state <> 'cancelled' OR cancel_reason IS NOT NULL),
    CHECK (profile_id IS NOT NULL OR state = 'deleting'),
    CHECK (core_end IS NOT NULL OR (kind = 'instant' AND max_end IS NOT NULL)),
    CHECK (core_end IS NULL OR core_end > core_start),
    CHECK (kind <> 'single' OR (prog_title IS NOT NULL AND prog_start_utc IS NOT NULL))
) STRICT;
-- LS-08, LS-11
CREATE INDEX live_recordings_profile ON live_recordings (profile_id, state, core_start DESC);
-- planner at the start
CREATE INDEX live_recordings_due ON live_recordings (core_start)
    WHERE state IN ('scheduled', 'waiting', 'recording', 'recording_gap');
-- quota, LA-16, foreign key
CREATE INDEX live_recordings_account ON live_recordings (account_id);
-- reconcile, tombstone, foreign key
CREATE INDEX live_recordings_channel ON live_recordings (channel_id, core_start);
-- RD-10: broadcast twice is one
CREATE UNIQUE INDEX live_recordings_single_once ON live_recordings (profile_id, channel_id, prog_start_utc, prog_title_norm)
    WHERE kind = 'single' AND state NOT IN ('cancelled', 'deleting');
-- 11 2.5
CREATE UNIQUE INDEX live_recordings_manual_once ON live_recordings (profile_id, channel_id, core_start, core_end)
    WHERE kind = 'manual' AND state NOT IN ('cancelled', 'deleting');
-- one running instant recording per channel
CREATE UNIQUE INDEX live_recordings_instant_once ON live_recordings (profile_id, channel_id)
    WHERE kind = 'instant' AND state IN ('waiting', 'recording', 'recording_gap');
-- livetv.dvr.retention
CREATE INDEX live_recordings_retention ON live_recordings (ended_at)
    WHERE retention_days IS NOT NULL AND keep = 0 AND state IN ('completed', 'incomplete');
-- livetv.dvr.purge
CREATE INDEX live_recordings_deleting ON live_recordings (updated_at) WHERE state = 'deleting';

CREATE TABLE live_recording_parts (
    recording_id TEXT    NOT NULL REFERENCES live_recordings (id) ON DELETE CASCADE,
    seq          INTEGER NOT NULL CHECK (seq BETWEEN 1 AND 999999),
    storage_id   INTEGER NOT NULL REFERENCES live_storage (id),
    -- source of the part
    stream_id    INTEGER REFERENCES live_channel_streams (id) ON DELETE SET NULL,
    started_at   INTEGER NOT NULL,
    ended_at     INTEGER,
    -- unfolded 64-bit time (05 3.4)
    first_pts    INTEGER,
    last_pts     INTEGER,
    -- secured size (after fdatasync)
    bytes        INTEGER NOT NULL DEFAULT 0 CHECK (bytes >= 0),
    data_errors  INTEGER NOT NULL DEFAULT 0 CHECK (data_errors >= 0),
    -- stream parameters of the section
    params       TEXT    CHECK (params IS NULL OR json_valid(params)),
    state        TEXT    NOT NULL DEFAULT 'open' CHECK (state IN ('open', 'closed', 'hung', 'missing')),
    PRIMARY KEY (recording_id, seq)
) STRICT, WITHOUT ROWID;
-- use per location, foreign key
CREATE INDEX live_recording_parts_storage ON live_recording_parts (storage_id);
-- RD-04
CREATE INDEX live_recording_parts_stream ON live_recording_parts (stream_id) WHERE stream_id IS NOT NULL;
-- recovery at the start
CREATE INDEX live_recording_parts_open ON live_recording_parts (state) WHERE state IN ('open', 'hung');

CREATE TABLE live_recording_gaps (
    recording_id TEXT    NOT NULL REFERENCES live_recordings (id) ON DELETE CASCADE,
    seq          INTEGER NOT NULL CHECK (seq >= 1),
    started_at   INTEGER NOT NULL,
    -- NULL: the gap is running
    ended_at     INTEGER,
    reason       TEXT    NOT NULL CHECK (reason IN ('source_interrupted', 'source_switched', 'source_unreachable',
                                                    'source_encrypted', 'storage_full', 'storage_missing',
                                                    'disk_too_slow', 'server_not_running', 'stopped_by_admin',
                                                    'channel_disabled', 'source_removed')),
    -- the part before
    after_part   INTEGER,
    PRIMARY KEY (recording_id, seq),
    CHECK (ended_at IS NULL OR ended_at >= started_at)
) STRICT, WITHOUT ROWID;

ALTER TABLE accounts    ADD COLUMN can_live_record INTEGER NOT NULL DEFAULT 0 CHECK (can_live_record IN (0, 1));
ALTER TABLE profiles    ADD COLUMN can_live_record INTEGER NOT NULL DEFAULT 0 CHECK (can_live_record IN (0, 1));
ALTER TABLE invitations ADD COLUMN can_live_record INTEGER NOT NULL DEFAULT 0 CHECK (can_live_record IN (0, 1));

UPDATE accounts SET can_live_record = 1 WHERE role = 'admin';

UPDATE profiles SET can_live_record = 1
WHERE (SELECT min(profiles.max_rating, a.max_rating) FROM accounts AS a WHERE a.id = profiles.account_id) >= 18;

ALTER TABLE accounts    ADD COLUMN live_quota_bytes INTEGER CHECK (live_quota_bytes IS NULL OR live_quota_bytes >= 0);
ALTER TABLE invitations ADD COLUMN live_quota_bytes INTEGER CHECK (live_quota_bytes IS NULL OR live_quota_bytes >= 0);

ALTER TABLE live_sessions ADD COLUMN recording_id TEXT REFERENCES live_recordings (id) ON DELETE SET NULL;
CREATE INDEX live_sessions_recording ON live_sessions (recording_id) WHERE recording_id IS NOT NULL;

ALTER TABLE live_config ADD COLUMN dvr_pre_minutes INTEGER NOT NULL DEFAULT 2
    CHECK (dvr_pre_minutes BETWEEN 0 AND 30);
ALTER TABLE live_config ADD COLUMN dvr_post_minutes INTEGER NOT NULL DEFAULT 10
    CHECK (dvr_post_minutes BETWEEN 0 AND 60);
-- only a suggestion in the planner (E-28-47 (a)); NULL: "until I delete"
ALTER TABLE live_config ADD COLUMN dvr_retention_suggestion INTEGER
    CHECK (dvr_retention_suggestion IS NULL OR dvr_retention_suggestion IN (7, 14, 30, 90));
ALTER TABLE live_config ADD COLUMN dvr_instant_max_hours INTEGER NOT NULL DEFAULT 4
    CHECK (dvr_instant_max_hours BETWEEN 1 AND 12);
ALTER TABLE live_config ADD COLUMN dvr_follow_epg INTEGER NOT NULL DEFAULT 1
    CHECK (dvr_follow_epg IN (0, 1));
ALTER TABLE live_config ADD COLUMN dvr_warmup_seconds INTEGER NOT NULL DEFAULT 30
    CHECK (dvr_warmup_seconds BETWEEN 10 AND 120);
-- NULL: no limit (factory, E-28-49 (B))
ALTER TABLE live_config ADD COLUMN dvr_max_concurrent INTEGER
    CHECK (dvr_max_concurrent IS NULL OR dvr_max_concurrent BETWEEN 1 AND 100);
-- 20 GB per account (E-28-39), GB = 10^9
ALTER TABLE live_config ADD COLUMN default_quota_bytes INTEGER NOT NULL DEFAULT 20000000000
    CHECK (default_quota_bytes >= 0);

COMMIT;
PRAGMA foreign_key_check;
PRAGMA foreign_keys=ON;
