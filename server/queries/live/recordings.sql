-- The recordings as the planner and the recording service keep them (package store/liveq, concept
-- 28 stage 5, 07-datenmodell.md 3.9, 5.1a, 8.3, 10.1, 10.2, 10.5; 11-dvr.md 3, 4, 8; owner: package
-- live/dvr, the planner P5). Times are Unix milliseconds. Every change of a recording is a
-- conditional UPDATE on its state (07 8.3); a change of an appointment raises rev (RD-15). The
-- access of a profile to a row is in recordings_access.sql.

-- name: LiveAccountUsage :one
-- The one use of the quota (07 5.1a, RD-14) for every place: start, planner, preview, the
-- administration and the API. Missing files count 0, a running recording the larger of written and
-- expected, every other row (also deleting, until its files are gone) its written bytes.
-- own_bytes is the part of the profile @profile_id (0: none). A cancelled recording counts its data
-- like any other (eighth amendment to question 37, 1.12.2026); without data it counts nothing. "With
-- data" is saved bytes or a part that is not missing (the end state counts parts the same way, also
-- a part still open or hung of a recording stopped early).
SELECT CAST(ifnull(sum(CASE WHEN files_missing = 1 THEN 0
                            WHEN state IN ('waiting', 'recording', 'recording_gap') THEN max(bytes, ifnull(expected_bytes, 0))
                            ELSE bytes END), 0) AS INTEGER) AS used_bytes,
       CAST(ifnull(sum(CASE WHEN profile_id IS NOT @profile_id OR files_missing = 1 THEN 0
                            WHEN state IN ('waiting', 'recording', 'recording_gap') THEN max(bytes, ifnull(expected_bytes, 0))
                            ELSE bytes END), 0) AS INTEGER) AS own_bytes,
       CAST(ifnull(sum(state <> 'cancelled' OR bytes > 0 OR
                       EXISTS (SELECT 1 FROM live_recording_parts AS p WHERE p.recording_id = live_recordings.id AND p.state <> 'missing')), 0) AS INTEGER) AS recordings
FROM live_recordings
WHERE account_id = @account_id AND state NOT IN ('scheduled', 'suspended');

-- name: DvpAccountQuota :one
-- The quota of an account: its own, or the default of the settings (E-28-39).
SELECT CAST(coalesce(a.live_quota_bytes, c.default_quota_bytes) AS INTEGER) AS quota_bytes,
       a.live_quota_bytes AS own_quota
FROM accounts AS a, live_config AS c
WHERE a.id = @account_id AND c.id = 1;

-- name: DvpAccounts :many
-- The accounts with their quota for the administration (LA-16, LA-22): numbers only.
SELECT a.id, a.email, a.live_quota_bytes AS own_quota,
       CAST(coalesce(a.live_quota_bytes, c.default_quota_bytes) AS INTEGER) AS quota_bytes
FROM accounts AS a, live_config AS c
WHERE c.id = 1
ORDER BY a.id;

-- name: DvpAccountForecast :one
-- The expected bytes of the appointments of an account that begin writing before @until.
SELECT CAST(ifnull(sum(ifnull(expected_bytes, 0)), 0) AS INTEGER) AS bytes, CAST(count(*) AS INTEGER) AS n
FROM live_recordings
WHERE account_id = @account_id AND state = 'scheduled' AND core_start - pre_minutes * 60000 < @until;

-- name: DvpProfileForecast :one
-- The expected bytes of the appointments of one profile.
SELECT CAST(ifnull(sum(ifnull(expected_bytes, 0)), 0) AS INTEGER) AS bytes, CAST(count(*) AS INTEGER) AS n
FROM live_recordings
WHERE profile_id = @profile_id AND state IN ('scheduled', 'suspended');

-- name: DvpCountRunning :one
SELECT CAST(count(*) AS INTEGER) FROM live_recordings WHERE state IN ('waiting', 'recording', 'recording_gap');

-- name: DvpImpact :one
-- What an update would interrupt (04 14.8, E-28-48 (a)): the running recordings and the
-- appointments that begin writing before @until.
SELECT CAST(ifnull(sum(state IN ('waiting', 'recording', 'recording_gap')), 0) AS INTEGER) AS running,
       CAST(ifnull(sum(state = 'scheduled' AND core_start - pre_minutes * 60000 < @until), 0) AS INTEGER) AS starting
FROM live_recordings
WHERE state IN ('scheduled', 'waiting', 'recording', 'recording_gap');

-- name: DvpInsert :exec
INSERT INTO live_recordings (id, kind, profile_id, account_id, owner_age_limited, channel_id, channel_name, channel_number,
    rev, core_start, core_end, max_end, pre_minutes, post_minutes, title, subtitle, description, categories, year, image_key,
    epg_source_id, epg_xmltv_id, prog_start_utc, prog_stop_utc, prog_title, prog_title_norm, prog_subtitle,
    prog_episode_ns, prog_episode_onscreen, prog_ext_id, prog_match_state, state, expected_bytes, retention_days,
    created_at, updated_at)
VALUES (@id, @kind, @profile_id, @account_id, @owner_age_limited, @channel_id, @channel_name, sqlc.narg('channel_number'),
    0, @core_start, sqlc.narg('core_end'), sqlc.narg('max_end'), @pre_minutes, @post_minutes, @title,
    sqlc.narg('subtitle'), sqlc.narg('description'), NULL, NULL, NULL,
    sqlc.narg('epg_source_id'), sqlc.narg('epg_xmltv_id'), sqlc.narg('prog_start_utc'), sqlc.narg('prog_stop_utc'),
    sqlc.narg('prog_title'), sqlc.narg('prog_title_norm'), sqlc.narg('prog_subtitle'), sqlc.narg('prog_episode_ns'),
    sqlc.narg('prog_episode_onscreen'), sqlc.narg('prog_ext_id'), sqlc.narg('prog_match_state'), @state,
    sqlc.narg('expected_bytes'), sqlc.narg('retention_days'), @now, @now);

-- name: DvpSame :one
-- The row an equal create meets (11 2.5, RD-10): the same programme, the same manual times, or the
-- running instant recording of the profile on the channel.
SELECT id FROM live_recordings
WHERE profile_id = @profile_id AND channel_id = @channel_id AND kind = @kind
  AND ((kind = 'single' AND prog_start_utc = sqlc.narg('prog_start_utc') AND prog_title_norm = sqlc.narg('prog_title_norm')
        AND state NOT IN ('cancelled', 'deleting'))
    OR (kind = 'manual' AND core_start = @core_start AND core_end = sqlc.narg('core_end') AND state NOT IN ('cancelled', 'deleting'))
    OR (kind = 'instant' AND state IN ('waiting', 'recording', 'recording_gap')))
LIMIT 1;

-- name: DvpGet :one
SELECT * FROM live_recordings WHERE id = @id;

-- name: DvpDue :many
-- The planner at the start and after a jump of the clock (11 3.2): every appointment and every
-- running recording.
SELECT * FROM live_recordings
WHERE state IN ('scheduled', 'waiting', 'recording', 'recording_gap')
ORDER BY core_start, id;

-- name: DvpStart :execrows
-- The start of writing (07 8.3, RD-14, RD-15): the appointment is unchanged (rev), the quota of the
-- account takes its expected size (@used_bytes from LiveAccountUsage in the same write
-- transaction) and the maximum of concurrent recordings (@running in the same transaction, 0 = no
-- maximum) is not reached. The writer moves it on from waiting at its first keyframe.
UPDATE live_recordings SET state = 'waiting', started_at = coalesce(started_at, @now), updated_at = @now
WHERE id = @id AND state = 'scheduled' AND rev = @rev
  AND CAST(@used_bytes AS INTEGER) + ifnull(expected_bytes, 0) <= CAST(@quota_bytes AS INTEGER)
  AND (CAST(@max_concurrent AS INTEGER) = 0 OR CAST(@running AS INTEGER) < CAST(@max_concurrent AS INTEGER));

-- name: DvpFailScheduled :execrows
-- An appointment that cannot start: quota, server, channel, location, the server did not run.
UPDATE live_recordings SET state = 'failed', fail_reason = @fail_reason, ended_at = @now, updated_at = @now
WHERE id = @id AND state IN ('scheduled', 'waiting');

-- name: DvpFinish :execrows
-- The end of a running recording with the result of its writer.
UPDATE live_recordings
SET state = @state, fail_reason = sqlc.narg('fail_reason'), cancel_reason = sqlc.narg('cancel_reason'),
    ended_at = @ended_at, updated_at = @now,
    bytes = (SELECT CAST(coalesce(sum(p.bytes), 0) AS INTEGER) FROM live_recording_parts AS p WHERE p.recording_id = @id)
WHERE id = @id AND state IN ('waiting', 'recording', 'recording_gap');

-- name: DvpFirstGap :one
SELECT reason FROM live_recording_gaps WHERE recording_id = @recording_id ORDER BY seq LIMIT 1;

-- name: DvpGaps :many
SELECT * FROM live_recording_gaps WHERE recording_id = @recording_id ORDER BY seq;

-- name: DvpPartRows :many
SELECT recording_id, seq, storage_id, state, params FROM live_recording_parts WHERE recording_id = @recording_id ORDER BY seq;

-- name: DvpUpdateTimes :execrows
-- A change of an appointment (11 3.2 step 4): new times raise rev, the planner reads the row again.
UPDATE live_recordings
SET core_start = @core_start, core_end = sqlc.narg('core_end'), max_end = sqlc.narg('max_end'), pre_minutes = @pre_minutes,
    post_minutes = @post_minutes, channel_id = @channel_id, channel_name = @channel_name,
    channel_number = sqlc.narg('channel_number'), expected_bytes = sqlc.narg('expected_bytes'), rev = rev + 1,
    updated_at = @now
WHERE id = @id AND rev = @rev AND state IN ('scheduled', 'suspended', 'waiting', 'recording', 'recording_gap');

-- name: DvpUpdateKeep :execrows
-- Retention, the mark keep and the acknowledged notes; no rev, the planner does not care.
UPDATE live_recordings SET retention_days = sqlc.narg('retention_days'), keep = @keep, acked_warnings = @acked_warnings,
    updated_at = @now
WHERE id = @id AND state <> 'deleting';

-- name: DvpChooseCandidate :execrows
-- The profile chose one of the candidates of an ambiguous appointment (11 2.3).
UPDATE live_recordings
SET core_start = @core_start, core_end = @core_end, prev_core_start = core_start, adjusted_at = @now,
    prog_start_utc = @core_start, prog_stop_utc = @core_end, prog_title = @prog_title, prog_title_norm = @prog_title_norm,
    prog_subtitle = sqlc.narg('prog_subtitle'), prog_episode_ns = sqlc.narg('prog_episode_ns'),
    prog_episode_onscreen = sqlc.narg('prog_episode_onscreen'), prog_ext_id = sqlc.narg('prog_ext_id'),
    prog_match_state = 'exact', expected_bytes = sqlc.narg('expected_bytes'), rev = rev + 1, updated_at = @now
WHERE id = @id AND rev = @rev AND state IN ('scheduled', 'suspended');

-- name: DvpConflicts :exec
UPDATE live_recordings SET conflicts = @conflicts WHERE id = @id AND state <> 'deleting';

-- name: DvpDeleteAppointment :execrows
-- A cancelled appointment without data goes at once (11 3.6).
DELETE FROM live_recordings WHERE id = @id AND state IN ('scheduled', 'suspended');

-- name: DvpSkipAppointment :execrows
-- An appointment of a rule the profile left out (deleteLiveRecording, with or without skip;
-- interpretation Z-7): it stays as cancelled (skipped) until its time is over, so expand does not
-- plan it again (07 9, W-17); expand removes it afterwards.
UPDATE live_recordings SET state = 'cancelled', cancel_reason = 'skipped', rev = rev + 1, updated_at = @now
WHERE id = @id AND kind = 'rule' AND state IN ('scheduled', 'suspended');

-- name: DvpMarkDeleting :execrows
-- The deletion of a recording (07 10.5 step 1): never a running one; the files go with the purge.
UPDATE live_recordings SET state = 'deleting', rev = rev + 1, updated_at = @now
WHERE id = @id AND state IN ('completed', 'incomplete', 'failed', 'cancelled');

-- name: DvpBellDeleted :exec
-- The bell entry of the owning profile when the primary profile deleted its recording (07 10.5,
-- E-28-43 (B), 11 11), in the transaction of the deletion; one per recording.
INSERT INTO notifications (profile_id, kind, live_ref, live_detail, dedupe_key, created_at)
VALUES (@profile_id, 'live_recording_deleted', @id, @live_detail, 'live:' || @id || ':live_recording_deleted', @now)
ON CONFLICT (profile_id, dedupe_key) DO NOTHING;

-- name: DvpSuspend :execrows
-- The right Aufnahmen went off (E-28-41 (a)): the appointments rest.
UPDATE live_recordings SET state = 'suspended', rev = rev + 1, updated_at = @now
WHERE profile_id = @profile_id AND state = 'scheduled';

-- name: DvpWake :execrows
-- The right came back: the resting appointments are planned again.
UPDATE live_recordings SET state = 'scheduled', rev = rev + 1, updated_at = @now
WHERE profile_id = @profile_id AND state = 'suspended';

-- name: DvpProfilesOfAccount :many
-- The profiles of an account with the switches of the right Aufnahmen (07 4.2).
SELECT p.id, p.account_id, p.can_live_tv AS profile_tv, p.can_live_record AS profile_record,
       a.can_live_tv AS account_tv, a.can_live_record AS account_record
FROM profiles AS p JOIN accounts AS a ON a.id = p.account_id
WHERE p.account_id = @account_id AND (CAST(@profile_id AS INTEGER) = 0 OR p.id = CAST(@profile_id AS INTEGER))
ORDER BY p.id;

-- name: DvpRunningOf :many
-- The running recordings of a profile or (profile 0) of every profile of an account.
SELECT id FROM live_recordings
WHERE account_id = @account_id AND (CAST(@profile_id AS INTEGER) = 0 OR profile_id = CAST(@profile_id AS INTEGER))
  AND state IN ('waiting', 'recording', 'recording_gap');

-- name: DvpDeletingProfile :execrows
-- The hook in the transaction that deletes a profile (07 10.1 step 2): SQL only.
UPDATE live_recordings SET state = 'deleting', rev = rev + 1, updated_at = @now
WHERE profile_id = @profile_id AND state NOT IN ('waiting', 'recording', 'recording_gap', 'deleting');

-- name: DvpDeletingAccount :execrows
-- The hook in the transaction that deletes an account (07 10.2): SQL only; the account goes too.
UPDATE live_recordings SET state = 'deleting', rev = rev + 1, updated_at = @now, account_id = NULL
WHERE account_id = @account_id AND state NOT IN ('waiting', 'recording', 'recording_gap');

-- name: DvpRunningCount :one
SELECT CAST(count(*) AS INTEGER) FROM live_recordings
WHERE (profile_id = @profile_id OR account_id = @account_id) AND state IN ('waiting', 'recording', 'recording_gap');

-- name: DvpRetention :execrows
-- livetv.dvr.retention (11 8.2, A-4): only the period the profile chose, never a kept, a running or
-- a played one (a live session has it as its source); a cancelled one with data expires as well
-- (eighth amendment to question 37).
UPDATE live_recordings SET state = 'deleting', rev = rev + 1, updated_at = @now
WHERE retention_days IS NOT NULL AND keep = 0
  AND (state IN ('completed', 'incomplete')
       OR (state = 'cancelled' AND (bytes > 0 OR
           EXISTS (SELECT 1 FROM live_recording_parts AS p WHERE p.recording_id = live_recordings.id AND p.state <> 'missing'))))
  AND ended_at + retention_days * 86400000 <= @now
  AND NOT EXISTS (SELECT 1 FROM live_sessions AS s WHERE s.recording_id = live_recordings.id AND s.ended_at IS NULL);

-- name: DvpDeleting :many
-- livetv.dvr.purge: the rows whose files go, oldest first.
SELECT id FROM live_recordings WHERE state = 'deleting' ORDER BY updated_at, id LIMIT @lim;

-- name: DvpPurgeRow :execrows
-- The last step of a deletion (07 10.5 step 4): the parts and gaps go with the row.
DELETE FROM live_recordings WHERE id = @id AND state = 'deleting';

-- name: DvpChannel :one
-- A channel as the planner sees it, without a session (11 3.2: no sign-in): usable means enabled,
-- not missing and not deleted (K-4).
SELECT id, name, number, bitrate_kbps,
       CAST(enabled = 1 AND missing_since IS NULL AND deleted_at IS NULL AS INTEGER) AS usable
FROM live_channels WHERE id = @id;

-- name: DvpOverlapping :many
-- The appointments and running recordings of every profile whose writing overlaps [@from, @to):
-- the server cap (K-3) counts them without title, account or profile.
SELECT id, profile_id, account_id, channel_id, core_start, core_end, max_end, pre_minutes, post_minutes, state,
       prog_title_norm, prog_subtitle, kind
FROM live_recordings
WHERE state IN ('scheduled', 'waiting', 'recording', 'recording_gap')
  AND core_start - pre_minutes * 60000 < @to
  AND coalesce(core_end + post_minutes * 60000, max_end) > @from;

-- name: DvpEarlierScheduled :one
-- The expected bytes of the other appointments of an account that begin writing up to @before
-- (K-1: up to this appointment, 11 4.1), and of every account (K-2).
SELECT CAST(ifnull(sum(CASE WHEN account_id = @account_id THEN ifnull(expected_bytes, 0) END), 0) AS INTEGER) AS account_bytes,
       CAST(ifnull(sum(ifnull(expected_bytes, 0)), 0) AS INTEGER) AS all_bytes
FROM live_recordings
WHERE state = 'scheduled' AND id <> @id AND core_start - pre_minutes * 60000 <= @before;

-- name: DvpProfileIsPrimary :one
SELECT is_default FROM profiles WHERE id = @id;
