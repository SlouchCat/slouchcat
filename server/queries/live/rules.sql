-- The rules of the recordings (package store/liveq, concept 28 stage 6, 07-datenmodell.md 3.9, 8.3;
-- 08 2.5, 3.6; 11-dvr.md 2.1, 2.4, 2.5; owner: package live/dvr, P3): create, change and end a rule,
-- clear its memory. The service finds the rule through the access rule of rules_access.sql first.
-- Times are Unix milliseconds.

-- name: DvqInsert :exec
-- A new rule. The same series (profile, title, channel or all channels) and the same recurring time
-- hit live_recording_rules_once and _recurring_once (RD-10).
INSERT INTO live_recording_rules (id, kind, profile_id, account_id, channel_id, all_channels, name, title_norm, epg_source_id,
    origin_prog_start, match_onscreen, match_subtitle, weekdays, start_minute, duration_minutes, tz, window_from_minute,
    window_to_minute, first_run_only, pre_minutes, post_minutes, retention_days, keep_last, state, created_at, updated_at)
VALUES (@id, @kind, @profile_id, @account_id, sqlc.narg('channel_id'), @all_channels, @name, sqlc.narg('title_norm'),
    sqlc.narg('epg_source_id'), sqlc.narg('origin_prog_start'), @match_onscreen, @match_subtitle, sqlc.narg('weekdays'),
    sqlc.narg('start_minute'), sqlc.narg('duration_minutes'), sqlc.narg('tz'), sqlc.narg('window_from_minute'),
    sqlc.narg('window_to_minute'), @first_run_only, @pre_minutes, @post_minutes, sqlc.narg('retention_days'), sqlc.narg('keep_last'),
    'active', @now, @now);

-- name: DvqSameSeries :one
-- The series of the profile a create or a change meets (live_recording_rules_once, RD-10); @channel_key
-- is its channel, 0 for all channels.
SELECT id FROM live_recording_rules
WHERE kind = 'series' AND profile_id = @profile_id AND title_norm = @title_norm
  AND ifnull(channel_id, 0) = CAST(@channel_key AS INTEGER) AND id <> @not_id;

-- name: DvqSameRecurring :one
-- The recurring rule of the profile a create or a change meets (live_recording_rules_recurring_once).
SELECT id FROM live_recording_rules
WHERE kind = 'recurring' AND profile_id = @profile_id AND channel_id = @channel_id AND weekdays = @weekdays
  AND start_minute = @start_minute AND duration_minutes = @duration_minutes AND id <> @not_id;

-- name: DvqUpdate :execrows
-- The change of a rule (Z-10), only when it is still the one the request read (updated_at).
UPDATE live_recording_rules
SET name = @name, channel_id = sqlc.narg('channel_id'), all_channels = @all_channels, match_onscreen = @match_onscreen,
    match_subtitle = @match_subtitle, weekdays = sqlc.narg('weekdays'), start_minute = sqlc.narg('start_minute'),
    duration_minutes = sqlc.narg('duration_minutes'), window_from_minute = sqlc.narg('window_from_minute'),
    window_to_minute = sqlc.narg('window_to_minute'), first_run_only = @first_run_only, pre_minutes = @pre_minutes,
    post_minutes = @post_minutes, retention_days = sqlc.narg('retention_days'), keep_last = sqlc.narg('keep_last'),
    updated_at = @now
WHERE id = @id AND updated_at = @was;

-- name: DvqRolls :many
-- The appointments of a series that take a changed pre- or post-roll: scheduled and before the
-- pre-roll, old and new (11 2.1, RD-15).
UPDATE live_recordings SET pre_minutes = @pre_minutes, post_minutes = @post_minutes, rev = rev + 1, updated_at = @now
WHERE rule_id = @rule_id AND state = 'scheduled' AND (pre_minutes <> @pre_minutes OR post_minutes <> @post_minutes)
  AND core_start - pre_minutes * 60000 > @now AND core_start - @pre_minutes * 60000 > @now
RETURNING id;

-- name: DvqEndAppointments :many
-- Ending a rule (interpretation Z-8): its appointments that have not begun and its left-out ones
-- without data go; waiting and running ones stay and end as planned.
DELETE FROM live_recordings
WHERE rule_id = @rule_id AND (state IN ('scheduled', 'suspended') OR (state = 'cancelled' AND cancel_reason = 'skipped' AND bytes = 0
  AND NOT EXISTS (SELECT 1 FROM live_recording_parts AS pt WHERE pt.recording_id = live_recordings.id)))
RETURNING id;

-- name: DvqEndedRecordings :many
-- The ended recordings of a rule that "Regel beenden" with "loeschen" deletes (running ones stay).
SELECT id FROM live_recordings
WHERE rule_id = @rule_id AND state IN ('completed', 'incomplete', 'failed', 'cancelled')
ORDER BY id;

-- name: DvqDelete :execrows
-- The rule goes; its remaining rows keep their key and lose the rule (ON DELETE SET NULL), its memory
-- goes with it (CASCADE).
DELETE FROM live_recording_rules WHERE id = @id;

-- name: DvqClearEpisodes :exec
-- "Gedaechtnis leeren" (11 2.4).
DELETE FROM live_rule_episodes WHERE rule_id = @rule_id;
