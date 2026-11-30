-- The reminders of the profiles (package store/liveq, concept 28 stage 2, 07-datenmodell.md 3.6,
-- 09 10; owner: package live/reminder). Times are Unix milliseconds. A reminder stores the
-- programme reference (column group P, 07 3.10) with the start as the guide shows it (with the
-- shift of the mapping). Reads for the viewers join the view live_visible_channels: a reminder on
-- a channel that is switched off, missing or deleted is not there (404, 09 10.5).

-- name: RemInsert :execrows
-- A new open reminder, unless the profile has @max_open open ones already (09 10.1): the count
-- and the insert are one statement, so two requests at once cannot pass the limit together.
INSERT INTO live_reminders (id, profile_id, account_id, lead_minutes, remind_at, state, channel_id, epg_source_id,
                            epg_xmltv_id, prog_start_utc, prog_stop_utc, prog_title, prog_title_norm, prog_subtitle,
                            prog_episode_ns, prog_episode_onscreen, prog_ext_id, prog_match_state, created_at, updated_at)
SELECT @id, @profile_id, @account_id, @lead_minutes, @remind_at, 'planned', @channel_id, sqlc.narg('epg_source_id'),
       sqlc.narg('epg_xmltv_id'), @prog_start_utc, sqlc.narg('prog_stop_utc'), @prog_title, @prog_title_norm,
       sqlc.narg('prog_subtitle'), sqlc.narg('prog_episode_ns'), sqlc.narg('prog_episode_onscreen'),
       sqlc.narg('prog_ext_id'), 'exact', @now, @now
WHERE (SELECT count(*) FROM live_reminders AS o WHERE o.profile_id = @profile_id AND o.state = 'planned') < @max_open;

-- name: RemDelete :exec
-- Removes a reminder whose job could not be queued (the create fails as a whole).
DELETE FROM live_reminders WHERE id = @id AND state = 'planned';

-- name: RemOpenFor :one
-- The open reminder of the profile for one programme (RD-20: at most one).
SELECT * FROM live_reminders
WHERE profile_id = @profile_id AND channel_id = @channel_id AND prog_start_utc = @start_utc
  AND prog_title_norm = @title_norm AND state = 'planned';

-- name: RemGetVisible :one
-- A reminder of the profile on a visible channel that the profile has not deleted and that was
-- not dropped (09 10.5: it leaves LS-13).
SELECT sqlc.embed(r)
FROM live_reminders r
JOIN live_visible_channels c ON c.id = r.channel_id
WHERE r.id = @id AND r.profile_id = @profile_id AND r.state IN ('planned', 'sent', 'missed');

-- name: RemList :many
-- LS-13: the reminders of the profile whose programme has not ended (an unknown end counts as open
-- for 24 hours, 09 4), by start.
SELECT sqlc.embed(r)
FROM live_reminders r
JOIN live_visible_channels c ON c.id = r.channel_id
WHERE r.profile_id = @profile_id AND r.state IN ('planned', 'sent', 'missed')
  AND COALESCE(r.prog_stop_utc, r.prog_start_utc + 86400000) > @now
ORDER BY r.prog_start_utc, r.id
LIMIT @lim OFFSET @off;

-- name: RemListCount :one
SELECT count(*)
FROM live_reminders r
JOIN live_visible_channels c ON c.id = r.channel_id
WHERE r.profile_id = @profile_id AND r.state IN ('planned', 'sent', 'missed')
  AND COALESCE(r.prog_stop_utc, r.prog_start_utc + 86400000) > @now;

-- name: RemSetLead :execrows
-- A new lead time of an open reminder.
UPDATE live_reminders SET lead_minutes = @lead_minutes, remind_at = @remind_at, updated_at = @now
WHERE id = @id AND state = 'planned';

-- name: RemCancel :execrows
-- The profile deletes its reminder (cancelled, 09 10.5); the cleanup removes the row later.
UPDATE live_reminders SET state = 'cancelled', updated_at = @now
WHERE id = @id AND profile_id = @profile_id AND state IN ('planned', 'sent', 'missed');

-- name: RemForFire :one
-- A reminder with what livetv.reminder.fire checks before it sends (09 10.3): the right "Live-TV"
-- of account and profile, whether the channel is still active (visible) and its name.
SELECT sqlc.embed(r),
       CAST(a.can_live_tv = 1 AND p.can_live_tv = 1 AS INTEGER) AS has_right,
       CAST(c.id IS NOT NULL AS INTEGER) AS channel_active,
       CAST(COALESCE(c.name, '') AS TEXT) AS channel_name
FROM live_reminders r
JOIN profiles p ON p.id = r.profile_id
JOIN accounts a ON a.id = r.account_id
LEFT JOIN live_visible_channels c ON c.id = r.channel_id
WHERE r.id = @id;

-- name: RemClaim :execrows
-- Marks an open reminder sent or missed when its moment is the one of the job (a moved reminder
-- has a new job, the old one finds another moment and does nothing, 09 10.5).
UPDATE live_reminders SET state = @state, updated_at = @now
WHERE id = @id AND state = 'planned' AND remind_at = @remind_at;

-- name: RemUnclaim :exec
-- Gives a reminder back to planned when its message could not be stored (the job runs again).
UPDATE live_reminders SET state = 'planned', updated_at = @now
WHERE id = @id AND state = 'sent' AND remind_at = @remind_at;

-- name: RemListToReconcile :many
-- The open reminders before their moment on active channels (09 6.3 step 1), with the name of the
-- channel for the inbox; like RemForFire only those whose profile and account have the right
-- "Live-TV": without it nothing is moved, dropped or told (09 10.5).
SELECT sqlc.embed(r), CAST(c.name AS TEXT) AS channel_name
FROM live_reminders r
JOIN live_visible_channels c ON c.id = r.channel_id
JOIN profiles p ON p.id = r.profile_id
JOIN accounts a ON a.id = r.account_id
WHERE r.state = 'planned' AND r.remind_at > @now AND a.can_live_tv = 1 AND p.can_live_tv = 1
ORDER BY r.channel_id, r.prog_start_utc, r.id;

-- name: RemMove :execrows
-- moved_auto: the programme was found again at another time or under another title (09 6.3); the
-- reminder takes its features and the new moment. A second open reminder of the profile for the
-- same programme fails on live_reminders_once.
UPDATE live_reminders
SET prog_start_utc = @prog_start_utc, prog_stop_utc = sqlc.narg('prog_stop_utc'), remind_at = @remind_at,
    prog_title = @prog_title, prog_title_norm = @prog_title_norm, epg_source_id = sqlc.narg('epg_source_id'), epg_xmltv_id = sqlc.narg('epg_xmltv_id'),
    prog_subtitle = sqlc.narg('prog_subtitle'), prog_episode_ns = sqlc.narg('prog_episode_ns'),
    prog_episode_onscreen = sqlc.narg('prog_episode_onscreen'), prog_ext_id = sqlc.narg('prog_ext_id'),
    prog_match_state = 'moved_auto', updated_at = @now
WHERE id = @id AND state = 'planned' AND remind_at = @old_remind_at;

-- name: RemSetMatch :execrows
-- exact or ambiguous: the times stay; exact takes the end as the guide has it now.
UPDATE live_reminders
SET prog_match_state = @prog_match_state, prog_stop_utc = sqlc.narg('prog_stop_utc'), updated_at = @now
WHERE id = @id AND state = 'planned';

-- name: RemDrop :execrows
-- missing: the programme is no longer in the guide, or the channel has no programme data any
-- more (09 6.3); no reminder is sent.
UPDATE live_reminders SET state = 'dropped', prog_match_state = 'missing', updated_at = @now
WHERE id = @id AND state = 'planned';

-- name: RemPrune :execrows
-- The cleanup of jobs.prune (09 10.5, 11): reminders that are done, and open ones that never
-- fired (their channel or right went away, 09 10.5), 7 days after the end of their programme, in
-- batches.
DELETE FROM live_reminders
WHERE id IN (SELECT o.id FROM live_reminders AS o
             WHERE COALESCE(o.prog_stop_utc, o.prog_start_utc + 86400000) < @before
             LIMIT @lim);
