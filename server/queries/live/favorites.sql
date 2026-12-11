-- Favourite channels of a profile, package 8 of concept 31 (sections 5.9 and 11.5, K31-F-52).
-- Keep these comments ASCII: sqlc counts bytes.

-- name: ListLiveFavorites :many
SELECT channel_id FROM live_favorites WHERE profile_id = @profile_id ORDER BY channel_id;

-- name: PutLiveFavorite :exec
INSERT INTO live_favorites (profile_id, channel_id) VALUES (@profile_id, @channel_id) ON CONFLICT DO NOTHING;

-- name: DeleteLiveFavorite :exec
DELETE FROM live_favorites WHERE profile_id = @profile_id AND channel_id = @channel_id;
