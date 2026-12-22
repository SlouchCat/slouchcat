-- The playback of the recordings (concept 32 section 11, package 5b): the probe, the progress per
-- profile and the played time. Package recording calls them after GetVisibleRecording found the
-- recording for the profile of the session; none of them answers with a title.

-- name: SetRecordingProbe :execrows
-- The probe of a recording, written once (section 11.2): a second probe of the same recording changes
-- nothing.
UPDATE recordings SET probe = @probe WHERE id = @id AND probe IS NULL;

-- name: AddRecordingWatchTime :exec
-- Adds played time to one quarter hour of a profile; a quarter never holds more than 15 minutes.
INSERT INTO recording_watch_time (profile_id, quarter, played_ms)
VALUES (@profile_id, @quarter, min(900000, @played_ms))
ON CONFLICT (profile_id, quarter) DO UPDATE SET
    played_ms = min(900000, recording_watch_time.played_ms + excluded.played_ms);

-- name: DeleteOldRecordingWatchTime :execrows
-- Played time older than the K-5 report needs (quarter < @before_quarter).
DELETE FROM recording_watch_time WHERE quarter < @before_quarter;

-- name: AddRecordingHistoryPlayed :execrows
-- The sum of the played time in the history row of a recording (section 16.2).
UPDATE recording_history SET played_ms = played_ms + @played_ms, updated_at = @now
WHERE recording_id = @recording_id;

-- name: SetRecordingProgress :exec
-- The last position of a profile in a recording and the duration at that time, with the marks of the
-- library (UpsertProgress): completed follows the newest report; watched_at is the time of a report
-- that meets the 90 % rule, NULL for one that does not, and the later of it and the stored one
-- stays, so a report below 90 % reopens the recording but never clears its check mark.
INSERT INTO recording_progress (profile_id, recording_id, position_ms, duration_ms, completed, watched_at, updated_at)
VALUES (@profile_id, @recording_id, @position_ms, @duration_ms, @completed, sqlc.narg('watched_at'), @now)
ON CONFLICT (profile_id, recording_id) DO UPDATE SET
    position_ms = excluded.position_ms, duration_ms = excluded.duration_ms,
    completed = excluded.completed, updated_at = excluded.updated_at,
    watched_at = CASE WHEN recording_progress.watched_at IS NULL OR excluded.watched_at > recording_progress.watched_at
                      THEN COALESCE(excluded.watched_at, recording_progress.watched_at) ELSE recording_progress.watched_at END;

-- name: GetRecordingProgress :one
SELECT position_ms, duration_ms, completed, watched_at, updated_at FROM recording_progress
WHERE profile_id = @profile_id AND recording_id = @recording_id;

-- name: ListRecordingProgress :many
-- The progress of a profile in the recordings of one page of a list.
SELECT recording_id, position_ms, duration_ms, completed, watched_at, updated_at FROM recording_progress
WHERE profile_id = @profile_id AND recording_id IN (sqlc.slice('recording_ids'));

-- name: RecordingVisibleToProfile :one
-- Whether the profile may still see the recording by the rights of the account and the profile and
-- the age rule (visible_recordings, section 9.3): the playback ends when it may not (5a's signal).
SELECT count(*) FROM visible_recordings WHERE profile_id = @profile_id AND recording_id = @recording_id;
