-- The playback of live recordings in live sessions (package store/liveq, concept 28 stage 5,
-- 11-dvr.md 6, 07-datenmodell.md 3.9; owner: package live, the sessions P7). The access to a
-- recording is checked by package live/dvr before any of these runs. Times are Unix milliseconds.

-- name: RcpPartParams :many
-- The stored parameters of the parts of a recording (live_recording_parts.params, JSON): the
-- decision of a session per section (11 6.2, LTV-020.22).
SELECT seq, params FROM live_recording_parts WHERE recording_id = @recording_id ORDER BY seq;

-- name: RcpSaveProgress :execrows
-- The progress of the owning profile (11 6.3, DR-21): only the row of that profile, never while the
-- recording is deleted; at most once a minute and at the end of a session.
UPDATE live_recordings
SET position_ms = @position_ms, watched = @watched, played_at = @now
WHERE id = @id AND profile_id = @profile_id AND state <> 'deleting';

-- name: RcpRunningInstant :one
-- The running instant recordings of a profile on a channel (LiveSessionActions.record, LD-04: the
-- player offers "Aufnehmen" only without one).
SELECT count(*) FROM live_recordings
WHERE profile_id = @profile_id AND channel_id = @channel_id AND kind = 'instant'
  AND state IN ('waiting', 'recording', 'recording_gap');
