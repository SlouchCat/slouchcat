-- The reads of the monitoring and of the checks of resting channels (concept 28 stage 3, streaming
-- 9.3 and 9.5, package live monitor.go and checks.go), and the last check of each channel. No
-- address, credential or programme title.

-- name: GetLiveChannelTrackFlags :one
-- What the administrator set for a channel: it has no sound or no picture although a source
-- announces one (streaming 9.3); the monitoring then expects no data on that track.
SELECT no_audio, no_video FROM live_channels WHERE id = ?;

-- name: ListLiveCheckFavorites :many
-- The visible channels that are a favourite of any profile (streaming 9.5 rule 1), each with the
-- source a check would most likely connect to: the one of its first present entry of an enabled
-- source that is not barred by its state; 0 without one. The check itself asks the resolver.
SELECT c.id,
       CAST(coalesce((SELECT s.source_id FROM live_channel_streams s JOIN live_sources src ON src.id = s.source_id
                      WHERE s.channel_id = c.id AND s.missing_since IS NULL AND src.enabled = 1
                        AND s.state NOT IN ('local_not_allowed', 'drm', 'encrypted', 'unsupported')
                      ORDER BY s.rank, s.id LIMIT 1), 0) AS INTEGER) AS source_id
FROM live_visible_channels c
WHERE c.id IN (SELECT f.channel_id FROM live_favorites f)
ORDER BY c.id;

-- name: ListLiveCheckChannels :many
-- Every visible channel with that source in channel number order: the other channels of the night
-- check, only when the administrator turned it on (idle_check_others, interpretation Z-7).
SELECT c.id,
       CAST(coalesce((SELECT s.source_id FROM live_channel_streams s JOIN live_sources src ON src.id = s.source_id
                      WHERE s.channel_id = c.id AND s.missing_since IS NULL AND src.enabled = 1
                        AND s.state NOT IN ('local_not_allowed', 'drm', 'encrypted', 'unsupported')
                      ORDER BY s.rank, s.id LIMIT 1), 0) AS INTEGER) AS source_id
FROM live_visible_channels c
ORDER BY coalesce(c.number, 2147483647), c.id;

-- name: ListLiveChannelChecks :many
-- The last check of every channel (migration 00097), read once at the start of the server.
SELECT channel_id, checked_at, reason FROM live_channel_checks;

-- name: SaveLiveChannelCheck :exec
-- Written before the check connects (AK-L-092 holds over a restart).
INSERT INTO live_channel_checks (channel_id, checked_at, reason) VALUES (@channel_id, @checked_at, @reason)
ON CONFLICT (channel_id) DO UPDATE SET checked_at = excluded.checked_at, reason = excluded.reason;

-- name: DeleteLiveChannelCheck :exec
-- A first check that made no connection after all.
DELETE FROM live_channel_checks WHERE channel_id = @channel_id;

-- name: ListLiveCheckRecordings :many
-- Stage 5 (AK-L-092 (2), interpretation Z-14; 11 11): the visible channels with a recording that
-- is planned or waits and starts writing (core start minus pre-roll) before @until and has not
-- ended at @now, each with the source of its first present entry and the earliest start of
-- writing. They deserve a check like a favourite, and an outage of their stream is reported to the
-- administrators from 30 minutes before. No title, profile or account.
SELECT c.id,
       CAST(coalesce((SELECT s.source_id FROM live_channel_streams s JOIN live_sources src ON src.id = s.source_id
                      WHERE s.channel_id = c.id AND s.missing_since IS NULL AND src.enabled = 1
                        AND s.state NOT IN ('local_not_allowed', 'drm', 'encrypted', 'unsupported')
                      ORDER BY s.rank, s.id LIMIT 1), 0) AS INTEGER) AS source_id,
       CAST(min(r.core_start - r.pre_minutes * 60000) AS INTEGER) AS write_start
FROM live_visible_channels c
JOIN live_recordings r ON r.channel_id = c.id
WHERE r.state IN ('scheduled', 'waiting')
  AND r.core_start - r.pre_minutes * 60000 < @until
  AND coalesce(r.core_end + r.post_minutes * 60000, r.max_end) > @now
GROUP BY c.id
ORDER BY c.id;
