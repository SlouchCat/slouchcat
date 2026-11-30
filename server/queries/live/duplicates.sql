-- Duplicate suggestions of live TV (concept 28 stage 1b, LA-07, 07 7.4): computed per request from
-- name_norm, tvg_id and url_fp, never stored; only the pairs marked "Kein Duplikat" are rows.

-- name: ListLiveDuplicateChannels :many
-- Every channel that is not a tombstone, with what a suggestion shows: the favourites (index
-- live_favorites_channel) and the source of the first source entry (live_channel_streams_channel).
SELECT c.id, c.name, c.name_norm, c.number, c.enabled, c.logo_state, c.logo_hash,
       CAST((SELECT count(*) FROM live_favorites f WHERE f.channel_id = c.id) AS INTEGER) AS favorites,
       CAST(COALESCE((SELECT src.name FROM live_channel_streams s JOIN live_sources src ON src.id = s.source_id
                      WHERE s.channel_id = c.id ORDER BY s.rank, s.id LIMIT 1), '') AS TEXT) AS source_name
FROM live_channels c
WHERE c.deleted_at IS NULL
ORDER BY c.id;

-- name: ListLiveDuplicateKeys :many
-- The EPG id and the address fingerprint of every source entry of a channel that is not a tombstone.
SELECT s.channel_id, s.source_id, s.tvg_id, s.url_fp
FROM live_channel_streams s
JOIN live_channels c ON c.id = s.channel_id AND c.deleted_at IS NULL
WHERE s.tvg_id IS NOT NULL OR s.url_fp IS NOT NULL;

-- name: ListLiveDuplicateDismissals :many
SELECT channel_a, channel_b FROM live_duplicate_dismissals;

-- name: ListLiveChannelDismissals :many
-- The pairs of one channel, as the other channel of each pair.
SELECT CAST(CASE WHEN channel_a = @channel_id THEN channel_b ELSE channel_a END AS INTEGER) AS other, created_at
FROM live_duplicate_dismissals
WHERE channel_a = @channel_id OR channel_b = @channel_id;

-- name: DismissLiveDuplicatePair :exec
-- channel_a is the smaller id of the pair (CHECK of the table); an existing pair stays.
INSERT OR IGNORE INTO live_duplicate_dismissals (channel_a, channel_b, created_at) VALUES (@channel_a, @channel_b, @now);

-- name: DeleteLiveChannelDismissals :exec
DELETE FROM live_duplicate_dismissals WHERE channel_a = @channel_id OR channel_b = @channel_id;
