-- Live TV stage 6 "Serien und wiederkehrende Aufnahmen" (concept 28, 07-datenmodell.md 3.9 and 11.2;
-- 11-dvr.md 2.1, 2.4, 3.5, 8.2; 18 4.9). Rules of a profile that create the appointments of a series or
-- of a recurring time, the memory of recorded episodes and the link from an appointment to its rule.
-- No search word, person, team or free text rule (AK-L-178), no end of a repetition, no "no repeated
-- episodes" switch (07 3.9, W-10, W-11), nothing from stages H, L, W, E (CLAUDE.md rule 11).
--
--   live_recording_rules  series rule (same normalised title on the channel of the chosen programme or
--                         on all channels visible to the profile, 09 7.3) or recurring rule (channel,
--                         weekdays, local start minute, duration, 11 3.5), word for word after 07 3.9.
--                         A series may carry the filters of E-28-53 (B): window of the start in local
--                         time (from > to runs over midnight), weekdays and first runs only; they
--                         count in the zone tz. state suspended is "ruht" (E-28-41 (a)), channel_gone:
--                         the channel of the rule was deleted or merged (07 10.4). A second equal rule
--                         hits live_recording_rules_once or _recurring_once and the service answers 200
--                         with the existing row (RD-10, 08 3.6). profile_id and account_id cascade:
--                         a deleted profile or account takes its rules along (07 10.1, 10.2).
--   live_rule_episodes    memory of the episodes a rule recorded (11 2.4), compared only within one EPG
--                         source (09 7.1). The primary key leads with rule_id, so it is also the index
--                         of the foreign key (RD-04).
--   live_recordings       rule_id (SET NULL: ending a rule with "keep" leaves its recordings) and
--                         rule_key (RD-09), with the rule (kind = 'rule') = (rule_key IS NOT NULL) as a
--                         column CHECK, because a table CHECK cannot be added later (07 11.2, pattern
--                         00067). SQLite checks it against the rows present: stage 5 writes no row of
--                         kind rule. One appointment per rule and key (live_recordings_rule_key), and
--                         the index of the foreign key for LS-11 (live_recordings_rule).
-- epg.db is not touched: is_rerun is there since stage 2 (epgschema version 2).

-- +goose Up
-- +goose NO TRANSACTION
PRAGMA foreign_keys=OFF;
BEGIN;

CREATE TABLE live_recording_rules (
    id                 TEXT    PRIMARY KEY CHECK (length(id) = 26),
    kind               TEXT    NOT NULL CHECK (kind IN ('series', 'recurring')),
    profile_id         INTEGER NOT NULL REFERENCES profiles (id) ON DELETE CASCADE,
    account_id         INTEGER NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
    channel_id         INTEGER REFERENCES live_channels (id),
    all_channels       INTEGER NOT NULL DEFAULT 0 CHECK (all_channels IN (0, 1)),
    name               TEXT    NOT NULL CHECK (length(name) BETWEEN 1 AND 200),
    -- series (09 7.3): chosen by the same normalised title, never by a search word
    title_norm         TEXT,
    -- source of the episode marks (compared only within it)
    epg_source_id      INTEGER,
    -- programme the rule started from (11 14.1)
    origin_prog_start  INTEGER,
    -- level C, 09 7.1
    match_onscreen     INTEGER NOT NULL DEFAULT 0 CHECK (match_onscreen IN (0, 1)),
    -- level D
    match_subtitle     INTEGER NOT NULL DEFAULT 0 CHECK (match_subtitle IN (0, 1)),
    -- recurring (11 3.5); weekdays and tz also as a filter of a series (E-28-53 (B))
    weekdays           INTEGER CHECK (weekdays IS NULL OR weekdays BETWEEN 1 AND 127),
    start_minute       INTEGER CHECK (start_minute IS NULL OR start_minute BETWEEN 0 AND 1439),
    duration_minutes   INTEGER CHECK (duration_minutes IS NULL OR duration_minutes BETWEEN 1 AND 720),
    tz                 TEXT    CHECK (tz IS NULL OR length(tz) BETWEEN 1 AND 64),
    -- filter of a series (E-28-53 (B)): window of the start in local time, from > to runs over midnight
    window_from_minute INTEGER CHECK (window_from_minute IS NULL OR window_from_minute BETWEEN 0 AND 1439),
    window_to_minute   INTEGER CHECK (window_to_minute IS NULL OR window_to_minute BETWEEN 0 AND 1439),
    -- "nur Erstausstrahlungen"
    first_run_only     INTEGER NOT NULL DEFAULT 0 CHECK (first_run_only IN (0, 1)),
    -- both kinds
    pre_minutes        INTEGER NOT NULL CHECK (pre_minutes BETWEEN 0 AND 30),
    post_minutes       INTEGER NOT NULL CHECK (post_minutes BETWEEN 0 AND 60),
    retention_days     INTEGER CHECK (retention_days IS NULL OR retention_days IN (7, 14, 30, 90)),
    keep_last          INTEGER CHECK (keep_last IS NULL OR keep_last BETWEEN 1 AND 50),
    state              TEXT    NOT NULL DEFAULT 'active' CHECK (state IN ('active', 'suspended', 'channel_gone')),
    created_at         INTEGER NOT NULL,
    updated_at         INTEGER NOT NULL,
    CHECK (kind <> 'series' OR (title_norm IS NOT NULL AND ((channel_id IS NOT NULL) <> (all_channels = 1)))),
    CHECK (kind <> 'recurring' OR (channel_id IS NOT NULL AND all_channels = 0 AND weekdays IS NOT NULL
                                   AND start_minute IS NOT NULL AND duration_minutes IS NOT NULL
                                   AND tz IS NOT NULL AND title_norm IS NULL
                                   AND window_from_minute IS NULL AND first_run_only = 0)),
    CHECK (kind <> 'series' OR (start_minute IS NULL AND duration_minutes IS NULL)),
    CHECK ((window_from_minute IS NULL) = (window_to_minute IS NULL)),
    CHECK ((weekdays IS NULL AND window_from_minute IS NULL) OR tz IS NOT NULL)
) STRICT;
-- LS-11 tabs
CREATE INDEX live_recording_rules_profile ON live_recording_rules (profile_id, kind);
-- livetv.dvr.expand
CREATE INDEX live_recording_rules_series ON live_recording_rules (title_norm)
    WHERE kind = 'series' AND state = 'active';
CREATE INDEX live_recording_rules_channel ON live_recording_rules (channel_id) WHERE channel_id IS NOT NULL;
-- foreign key
CREATE INDEX live_recording_rules_account ON live_recording_rules (account_id);
-- RD-10: the same series not twice per profile
CREATE UNIQUE INDEX live_recording_rules_once ON live_recording_rules (profile_id, title_norm, ifnull(channel_id, 0))
    WHERE kind = 'series';
-- 11 2.5
CREATE UNIQUE INDEX live_recording_rules_recurring_once
    ON live_recording_rules (profile_id, channel_id, weekdays, start_minute, duration_minutes)
    WHERE kind = 'recurring';

CREATE TABLE live_rule_episodes (
    rule_id        TEXT    NOT NULL REFERENCES live_recording_rules (id) ON DELETE CASCADE,
    epg_source_id  INTEGER NOT NULL,
    system         TEXT    NOT NULL CHECK (system IN ('xmltv_ns', 'dd_progid', 'onscreen', 'subtitle')),
    value          TEXT    NOT NULL CHECK (length(value) BETWEEN 1 AND 500),
    recorded_at    INTEGER NOT NULL,
    PRIMARY KEY (rule_id, epg_source_id, system, value)
) STRICT, WITHOUT ROWID;

ALTER TABLE live_recordings ADD COLUMN rule_id TEXT REFERENCES live_recording_rules (id) ON DELETE SET NULL;
-- built from marks that survive a move (RD-09); the column carries the rule of the table (07 11.2)
ALTER TABLE live_recordings ADD COLUMN rule_key TEXT CHECK ((kind = 'rule') = (rule_key IS NOT NULL));
CREATE UNIQUE INDEX live_recordings_rule_key ON live_recordings (rule_id, rule_key) WHERE rule_id IS NOT NULL;
-- LS-11, foreign key
CREATE INDEX live_recordings_rule ON live_recordings (rule_id, core_start) WHERE rule_id IS NOT NULL;

COMMIT;
PRAGMA foreign_key_check;
PRAGMA foreign_keys=ON;
