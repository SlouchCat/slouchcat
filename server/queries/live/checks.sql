-- The reads of the monitoring and of the checks of resting channels (concept 28 stage 3, streaming
-- 9.3 and 9.5, package live monitor.go and checks.go). Reads only. No address, credential or
-- programme title.

-- name: GetLiveChannelTrackFlags :one
-- What the administrator set for a channel: it has no sound or no picture although a source
-- announces one (streaming 9.3); the monitoring then expects no data on that track.
SELECT no_audio, no_video FROM live_channels WHERE id = ?;

-- name: ListLiveCheckFavorites :many
-- The visible channels that are a favourite of a profile that watched live TV since @since (a live
-- session seen since then; streaming 9.5 rule 1, review of stage 3 S1: favourites of profiles
-- nobody uses are not checked).
SELECT DISTINCT f.channel_id FROM live_favorites f
JOIN live_visible_channels c ON c.id = f.channel_id
WHERE EXISTS (SELECT 1 FROM live_sessions ls
              WHERE ls.profile_id = f.profile_id AND ls.kind = 'live' AND ls.last_seen_at >= @since)
ORDER BY f.channel_id;

-- name: ListLiveCheckChannels :many
-- Every visible channel in channel number order: the other channels of the night check, only when
-- the administrator turned it on (idle_check_others, interpretation Z-7).
SELECT id FROM live_visible_channels ORDER BY coalesce(number, 2147483647), id;
