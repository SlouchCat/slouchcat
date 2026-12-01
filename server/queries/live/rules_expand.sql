-- The appointments of the rules (package store/liveq, concept 28 stage 6, 07-datenmodell.md 3.9, 8.3,
-- 9; 11-dvr.md 2.1, 2.4, 3.5; owner: package live/dvr, expand P4). An appointment of a rule is a row of
-- live_recordings of kind rule with rule_id and rule_key (RD-09); expand writes only rows in the state
-- scheduled whose pre-roll has not begun (11 2.1, RD-15) and never moves one. Times are Unix
-- milliseconds.

-- name: DvxRule :one
SELECT * FROM live_recording_rules WHERE id = @id;

-- name: DvxActiveRules :many
-- Every active rule (the daily run and the run after an import).
SELECT id FROM live_recording_rules WHERE state = 'active' ORDER BY id;

-- name: DvxProfileRules :many
-- The active rules of a profile of the account (the right came back, 11 2.1).
SELECT id FROM live_recording_rules
WHERE profile_id = @profile_id AND account_id = @account_id AND state = 'active'
ORDER BY id;

-- name: DvxChannelRules :many
-- The active rules that may use a channel again (it is visible again, 11 2.1): its own rules and the
-- series on all channels.
SELECT id FROM live_recording_rules
WHERE state = 'active' AND (channel_id = @channel_id OR all_channels = 1)
ORDER BY id;

-- name: DvxRuleRows :many
-- Every row of a rule, by start.
SELECT * FROM live_recordings WHERE rule_id = @rule_id ORDER BY core_start, id;

-- name: DvxProfileProgrammes :many
-- The appointments and recordings of a profile with the title of a series outside the rule itself:
-- a series plans no programme and no reliable episode the profile has planned or recorded already
-- (09 7.1, 11 2.4, DR-10, AK-L-330, review M-4). A rule that is not stored passes an empty id.
SELECT id, state, channel_id, prog_start_utc, epg_source_id, prog_episode_ns, prog_ext_id
FROM live_recordings
WHERE profile_id = @profile_id AND prog_title_norm = @title_norm AND (rule_id IS NULL OR rule_id <> @rule_id)
  AND state IN ('scheduled', 'suspended', 'waiting', 'recording', 'recording_gap', 'completed');

-- name: DvxMemory :many
-- The memory of the episodes of a rule (11 2.4).
SELECT epg_source_id, system, value FROM live_rule_episodes WHERE rule_id = @rule_id;

-- name: DvxRemember :exec
-- One mark of an episode a rule recorded; a mark it holds already stays as it is.
INSERT INTO live_rule_episodes (rule_id, epg_source_id, system, value, recorded_at)
VALUES (@rule_id, @epg_source_id, @system, @value, @now)
ON CONFLICT (rule_id, epg_source_id, system, value) DO NOTHING;

-- name: DvxRuleMatch :one
-- The switches of levels C and D of a rule (09 7.1).
SELECT match_onscreen, match_subtitle FROM live_recording_rules WHERE id = @id;

-- name: DvxRight :one
-- The switches of the right "Aufnahmen" of the profile of a rule and of its account (07 4.2): expand
-- writes only while it is effective (security review N-1), read in its transaction.
SELECT a.can_live_tv AS account_tv, p.can_live_tv AS profile_tv, a.can_live_record AS account_record,
       p.can_live_record AS profile_record
FROM profiles p JOIN accounts a ON a.id = p.account_id
WHERE p.id = @profile_id AND a.id = @account_id;

-- name: DvxChannels :many
-- The channels a rule plans new appointments on: the visible ones (enabled, not missing, not
-- deleted); a channel that is not there keeps its appointments and gets no new ones (03 DR-16,
-- 07 10.4).
SELECT id, name, number, bitrate_kbps FROM live_visible_channels ORDER BY id;

-- name: DvxOwner :one
-- The age limit of the profile of a rule when an appointment is created (07 3.9 owner_age_limited).
SELECT CAST(min(p.max_rating, a.max_rating) < 18 AS INTEGER) AS age_limited
FROM profiles p JOIN accounts a ON a.id = p.account_id
WHERE p.id = @profile_id;

-- name: DvxInsert :exec
-- A new appointment of a rule. A key the rule has already hits live_recordings_rule_key.
INSERT INTO live_recordings (id, kind, profile_id, account_id, owner_age_limited, channel_id, channel_name, channel_number,
    rule_id, rule_key, rev, core_start, core_end, max_end, pre_minutes, post_minutes, title, subtitle, description,
    epg_source_id, epg_xmltv_id, prog_start_utc, prog_stop_utc, prog_title, prog_title_norm, prog_subtitle,
    prog_episode_ns, prog_episode_onscreen, prog_ext_id, prog_match_state, state, expected_bytes, retention_days,
    created_at, updated_at)
VALUES (@id, 'rule', @profile_id, @account_id, @owner_age_limited, @channel_id, @channel_name, sqlc.narg('channel_number'),
    @rule_id, @rule_key, 0, @core_start, @core_end, NULL, @pre_minutes, @post_minutes, @title,
    sqlc.narg('subtitle'), NULL,
    sqlc.narg('epg_source_id'), sqlc.narg('epg_xmltv_id'), sqlc.narg('prog_start_utc'), sqlc.narg('prog_stop_utc'),
    sqlc.narg('prog_title'), sqlc.narg('prog_title_norm'), sqlc.narg('prog_subtitle'), sqlc.narg('prog_episode_ns'),
    sqlc.narg('prog_episode_onscreen'), sqlc.narg('prog_ext_id'), sqlc.narg('prog_match_state'), 'scheduled',
    sqlc.narg('expected_bytes'), sqlc.narg('retention_days'), @now, @now);

-- name: DvxRemove :execrows
-- An appointment of a rule that no longer fits goes, only before its pre-roll (11 2.1).
DELETE FROM live_recordings
WHERE id = @id AND rule_id = @rule_id AND state = 'scheduled' AND core_start - pre_minutes * 60000 > @now;

-- name: DvxRetime :execrows
-- An appointment of a changed rule takes the new times and, for a renamed recurring rule, the new
-- title (interpretation Z-10, review L-8; a null title keeps it): only in the state scheduled and
-- before its pre-roll, with rev + 1 (RD-15).
UPDATE live_recordings
SET core_start = @core_start, core_end = @core_end, pre_minutes = @pre_minutes, post_minutes = @post_minutes,
    title = coalesce(sqlc.narg('title'), title), expected_bytes = sqlc.narg('expected_bytes'), rev = rev + 1,
    updated_at = @now
WHERE id = @id AND rule_id = @rule_id AND state = 'scheduled' AND core_start - pre_minutes * 60000 > @now;

-- name: DvxDropCancelled :execrows
-- The appointments of the rules the profile left out (skipped, without data) go once their
-- appointment is over (07 3.9, 9, W-17). With rule_id only those of that rule, without it those of
-- every rule, also of a rule that ended with keep (rule_id null). An appointment cancelled for
-- another reason (a deleted or merged channel, a revoked right) stays like a single one; only its key
-- goes back (DvxFreeKey, review N-2).
DELETE FROM live_recordings
WHERE kind = 'rule' AND state = 'cancelled' AND cancel_reason = 'skipped' AND bytes = 0
  AND core_end + post_minutes * 60000 <= @now
  AND (sqlc.narg('rule_id') IS NULL OR rule_id = sqlc.narg('rule_id'))
  AND NOT EXISTS (SELECT 1 FROM live_recording_parts p WHERE p.recording_id = live_recordings.id);

-- name: DvxFreeKey :execrows
-- An ended appointment of a rule whose key bars nothing hands it back before a new appointment takes
-- it (review M-2, interpretation Z-3): failed, incomplete, or cancelled without data and not left
-- out by the profile. It keeps its row until its own time is over.
UPDATE live_recordings SET rule_key = 'r:' || id
WHERE id = @id AND rule_id = @rule_id AND kind = 'rule' AND rule_key NOT GLOB 'r:*'
  AND (state IN ('failed', 'incomplete') OR (state = 'cancelled' AND cancel_reason <> 'skipped' AND bytes = 0));

-- name: DvxRetireKey :execrows
-- The key of an appointment that ended failed or incomplete goes back (interpretation Z-3): r:<id>,
-- so a later airing of the episode is planned (11 2.4).
UPDATE live_recordings SET rule_key = 'r:' || id
WHERE id = @id AND kind = 'rule' AND state IN ('failed', 'incomplete') AND rule_key NOT GLOB 'r:*';
