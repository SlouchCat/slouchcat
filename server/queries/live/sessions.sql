-- The live sessions of live TV (package store/liveq, concept 28, 04 T-9, T-21, T-22 and 10.3, 07 3.6;
-- owner: package live, live.Sessions). A session lives in memory; the row records its start, the
-- tune in force, a touch at most once a minute and its end (07 8.2). The channels a session showed
-- are written with the first delivered segment of a tune. Times are Unix milliseconds.

-- name: InsertLiveSession :exec
INSERT INTO live_sessions (id, session_id, account_id, profile_id, device_id, kind, channel_id, tune_seq,
                           started_at, last_seen_at)
VALUES (@id, sqlc.narg('session_id'), @account_id, @profile_id, sqlc.narg('device_id'), 'live', @channel_id,
        @tune_seq, @now, @now);

-- name: InsertLiveRecordingSession :exec
-- A session that plays a recording (stage 5, 11 6.1 (A)): kind recording, no channel, no tune row.
INSERT INTO live_sessions (id, session_id, account_id, profile_id, device_id, kind, recording_id, tune_seq,
                           started_at, last_seen_at)
VALUES (@id, sqlc.narg('session_id'), @account_id, @profile_id, sqlc.narg('device_id'), 'recording', @recording_id,
        1, @now, @now);

-- name: SetLiveSessionTune :exec
UPDATE live_sessions SET channel_id = @channel_id, tune_seq = @tune_seq, last_seen_at = @now
WHERE id = @id AND ended_at IS NULL;

-- name: TouchLiveSession :exec
UPDATE live_sessions SET last_seen_at = @now WHERE id = @id AND ended_at IS NULL;

-- name: EndLiveSession :execrows
UPDATE live_sessions SET ended_at = CAST(@now AS INTEGER), ended_by = CAST(@ended_by AS TEXT), last_seen_at = CAST(@now AS INTEGER)
WHERE id = @id AND ended_at IS NULL;

-- name: EndOpenLiveSessions :execrows
-- At startup no session runs, so every open one ended with the last process ('restart').
UPDATE live_sessions SET ended_at = CAST(@now AS INTEGER), ended_by = 'restart' WHERE ended_at IS NULL;

-- name: EndOpenLiveSessionTunes :exec
UPDATE live_session_tunes SET ended_at = CAST(@now AS INTEGER) WHERE ended_at IS NULL;

-- name: InsertLiveSessionTune :exec
-- The channel of a tune, once its first segment was delivered (07 3.6).
INSERT INTO live_session_tunes (session_id, seq, channel_id, shown_at)
VALUES (@session_id, @seq, @channel_id, @now)
ON CONFLICT (session_id, seq) DO NOTHING;

-- name: EndLiveSessionTune :exec
UPDATE live_session_tunes SET ended_at = CAST(@now AS INTEGER)
WHERE session_id = @session_id AND seq = @seq AND ended_at IS NULL;

-- name: GetLiveSessionOwner :one
-- The profile of a session row and whether it ended: an own ended session answers 410, any other
-- id 404 (RT-12).
SELECT profile_id, CAST(ended_at IS NOT NULL AS INTEGER) AS ended, CAST(coalesce(ended_by, '') AS TEXT) AS ended_by
FROM live_sessions WHERE id = @id;

-- name: PruneLiveSessions :execrows
-- Ended sessions stay 14 days (RD-12); their tunes go with them (ON DELETE CASCADE).
DELETE FROM live_sessions WHERE ended_at IS NOT NULL AND ended_at < CAST(@before AS INTEGER);

-- name: CheckLiveLogin :one
-- The recheck of a live session at most 30 s old (04 10.3, 08 4.2): the sign-in still authorises
-- (not revoked by logout, password change or role change, not expired, still on the profile of the
-- live session), and the switches "Live-TV" and "Timeshift" (stage 4) of account and profile. No row:
-- the sign-in is gone.
SELECT CAST(s.revoked_at IS NULL AND s.expires_at > @now AND s.profile_id = CAST(@profile_id AS INTEGER) AS INTEGER) AS valid,
       a.can_live_tv AS account_tv, p.can_live_tv AS profile_tv,
       a.can_live_timeshift AS account_timeshift, p.can_live_timeshift AS profile_timeshift
FROM sessions s
JOIN accounts a ON a.id = s.account_id
JOIN profiles p ON p.id = CAST(@profile_id AS INTEGER) AND p.account_id = s.account_id
WHERE s.id = @session_id;

-- name: GetLiveViewerNames :one
-- The names the administration shows for a viewer (listLiveIngests).
SELECT a.email AS account_email, p.name AS profile_name
FROM profiles p JOIN accounts a ON a.id = p.account_id
WHERE p.id = @profile_id;
