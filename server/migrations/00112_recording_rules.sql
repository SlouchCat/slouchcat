-- Series rules of the TV recordings, package 3b part 2 of concept 32 (sections 7.6, 7.7, 9.3, 12 and
-- 17.2). Times are Unix milliseconds in UTC. Package recording is the only reader and writer
-- (store/recordingq).
--
-- recording_rules: one row per series rule (K32-T-31). A rule has nothing to set: it belongs to an
-- account, names the profile that created it and holds exactly one channel.
--
--   * id: AUTOINCREMENT, so the id of a deleted rule never comes back: a write that read the rule
--     before it went can never hang its rows on a new rule.
--   * public_id: the id for the outside, a ULID like the recordings (section 13); never the row id.
--   * account_id, profile_id: the rule goes with the account; when its profile goes, the rows are
--     handed to the primary profile before the delete (section 9.4), so ON DELETE SET NULL only
--     catches a delete without that hook.
--   * sandbox_origin: 1 when the rule was created in sandbox mode (K32-S-17). A rule of the other
--     mode is never applied; a rule of sandbox mode plans only in its first 48 hours (K32-S-23).
--   * channel_id with channel_name: the channel and a copy of its name. The reference empties when
--     the channel goes; the rule then shows «Sender fehlt» and plans nothing (DVR-004).
--   * home_only: the channel was «Nur im Heimnetz» when the rule was created. Like a recording
--     (section 9.5) the stricter of this and the value of today decides whether the rule shows away
--     from home, so a rule whose channel went keeps the restriction.
--   * epg_source_id, epg_channel_id: the programme channel of the programme it was created from.
--   * title, series_id: the title of the series and the series id of the programme data, if any;
--     series_key is the digest the group of the recordings uses (K32-T-55), so one account, channel
--     and series has one rule per origin.
--   * limit_reached: the last application stopped at the limit of 500 planned recordings
--     (K32-S-15); the next one that is not stopped clears it.
--
-- recordings: rule_id stays a plain number (no rebuild of the table). A trigger empties it when its
-- rule goes, the copy of the recording stays (section 12). Per rule and programme start there is at
-- most one row, the marker «abgesagt» included (K32-T-32). series_key gets an index for the groups
-- of the list (K32-T-55).
--
-- visible_recording_rules: the one place of the visibility of a rule (section 9.3). A profile sees a
-- rule of its own account when account and profile have the TV right and, for a profile whose limit
-- (the lower of profile and account) is below 18, when at least one recording of the rule is visible
-- to it: a rule has no rating of its own.

-- +goose Up
-- +goose NO TRANSACTION
PRAGMA foreign_keys=OFF;
BEGIN;

CREATE TABLE recording_rules (
    id             INTEGER PRIMARY KEY AUTOINCREMENT,
    public_id      TEXT    NOT NULL UNIQUE CHECK (length(public_id) = 26),
    account_id     INTEGER NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
    profile_id     INTEGER REFERENCES profiles (id) ON DELETE SET NULL,
    sandbox_origin INTEGER NOT NULL CHECK (sandbox_origin IN (0, 1)),
    channel_id     INTEGER REFERENCES live_channels (id) ON DELETE SET NULL,
    channel_name   TEXT    NOT NULL CHECK (length(channel_name) BETWEEN 1 AND 100),
    home_only      INTEGER NOT NULL DEFAULT 0 CHECK (home_only IN (0, 1)),
    epg_source_id  INTEGER,
    epg_channel_id TEXT,
    title          TEXT    NOT NULL CHECK (length(title) BETWEEN 1 AND 65536),
    series_id      TEXT    CHECK (series_id IS NULL OR length(series_id) BETWEEN 1 AND 128),
    series_key     TEXT    NOT NULL CHECK (length(series_key) = 32),
    limit_reached  INTEGER NOT NULL DEFAULT 0 CHECK (limit_reached IN (0, 1)),
    created_at     INTEGER NOT NULL,
    updated_at     INTEGER NOT NULL
) STRICT;

CREATE UNIQUE INDEX recording_rules_one_per_series ON recording_rules (account_id, sandbox_origin, channel_id, series_key);
CREATE INDEX recording_rules_channel ON recording_rules (channel_id);
CREATE INDEX recording_rules_profile ON recording_rules (profile_id);

-- Not partial and not named recordings_*: the unique conditions of 00111 stay the only partial ones
-- (rows without a rule have rule_id NULL, and NULL values never collide in a unique index).
CREATE UNIQUE INDEX rule_recordings_one_per_airing ON recordings (rule_id, programme_start);
CREATE INDEX series_recordings ON recordings (account_id, series_key) WHERE series_key IS NOT NULL;

-- +goose StatementBegin
CREATE TRIGGER recording_rules_gone AFTER DELETE ON recording_rules
BEGIN
    UPDATE recordings SET rule_id = NULL WHERE rule_id = OLD.id;
END;
-- +goose StatementEnd

CREATE VIEW visible_recording_rules AS
SELECT p.id AS profile_id, u.id AS rule_id
FROM profiles AS p
JOIN accounts AS a ON a.id = p.account_id AND a.live_tv = 1
JOIN recording_rules AS u ON u.account_id = a.id
WHERE p.live_tv = 1
  AND (min(p.max_rating, a.max_rating) >= 18
       OR EXISTS (SELECT 1 FROM recordings AS r
                  JOIN visible_recordings AS v ON v.recording_id = r.id AND v.profile_id = p.id
                  WHERE r.rule_id = u.id));

COMMIT;
PRAGMA foreign_key_check;
PRAGMA foreign_keys=ON;
