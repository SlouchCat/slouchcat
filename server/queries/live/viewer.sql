-- The viewers of live TV (package store/liveq, concept 28, 07-datenmodell.md 5.1, 5.2; 08 3.2;
-- owner: package live, viewer service). Every query that reads channels reads the view
-- live_visible_channels, never the table (TestLiveViewerQueriesUseVisibleChannels): a disabled,
-- missing or deleted channel does not exist for a viewer. Favourites and recently watched channels
-- are bound to the profile of the sign-in; the id never comes from the request.

-- name: ListLiveVisibleChannels :many
-- Every visible channel with the state of the source entry that decides its health
-- (model.LiveHealthOf, which derives the viewer state from it), '' without an entry that counts. An
-- entry counts when it is present, its source is on and its access is there: no_access is a JSON
-- array of the sources without it (catalog.SourcesWithoutAccess), v0: the placeholder of a backup
-- without secrets. The first entry the server connects to decides; local_not_allowed only when
-- every entry that counts is. present_streams and present_on count the present entries and those of
-- a source that is on: model.LiveSourcesOff decides source_off from them (contract 1.54.0). The list
-- is filtered and paged in memory.
SELECT c.id, c.name, c.name_norm, c.sort_key, c.number, c.country, c.language, c.no_audio, c.no_video,
       c.logo_state, c.logo_hash,
       CAST(COALESCE((SELECT s.state FROM live_channel_streams s JOIN live_sources src ON src.id = s.source_id
                      WHERE s.channel_id = c.id AND s.missing_since IS NULL AND src.enabled = 1
                        AND s.source_id NOT IN (SELECT j.value FROM json_each(CAST(@no_access AS TEXT)) j)
                        AND COALESCE(s.url_enc, '') NOT GLOB 'v0:*' AND COALESCE(s.list_user_agent_enc, '') NOT GLOB 'v0:*'
                        AND COALESCE(s.list_referer_enc, '') NOT GLOB 'v0:*'
                      ORDER BY CASE WHEN s.state = 'local_not_allowed' THEN 2
                                    WHEN s.state IN ('drm', 'encrypted', 'unsupported') THEN 1 ELSE 0 END,
                               s.rank, s.id LIMIT 1), '') AS TEXT) AS stream_state,
       (SELECT count(*) FROM live_channel_streams s
        WHERE s.channel_id = c.id AND s.missing_since IS NULL) AS present_streams,
       (SELECT count(*) FROM live_channel_streams s JOIN live_sources src ON src.id = s.source_id
        WHERE s.channel_id = c.id AND s.missing_since IS NULL AND src.enabled = 1) AS present_on
FROM live_visible_channels c;

-- name: CountLiveVisibleChannels :one
-- The number of visible channels: the count of the entry livetv of my_media (discover).
SELECT count(*) FROM live_visible_channels;

-- name: GetLiveVisibleChannel :one
SELECT c.id, c.name, c.name_norm, c.sort_key, c.number, c.country, c.language, c.no_audio, c.no_video,
       c.logo_state, c.logo_hash,
       CAST(COALESCE((SELECT s.state FROM live_channel_streams s JOIN live_sources src ON src.id = s.source_id
                      WHERE s.channel_id = c.id AND s.missing_since IS NULL AND src.enabled = 1
                        AND s.source_id NOT IN (SELECT j.value FROM json_each(CAST(@no_access AS TEXT)) j)
                        AND COALESCE(s.url_enc, '') NOT GLOB 'v0:*' AND COALESCE(s.list_user_agent_enc, '') NOT GLOB 'v0:*'
                        AND COALESCE(s.list_referer_enc, '') NOT GLOB 'v0:*'
                      ORDER BY CASE WHEN s.state = 'local_not_allowed' THEN 2
                                    WHEN s.state IN ('drm', 'encrypted', 'unsupported') THEN 1 ELSE 0 END,
                               s.rank, s.id LIMIT 1), '') AS TEXT) AS stream_state,
       (SELECT count(*) FROM live_channel_streams s
        WHERE s.channel_id = c.id AND s.missing_since IS NULL) AS present_streams,
       (SELECT count(*) FROM live_channel_streams s JOIN live_sources src ON src.id = s.source_id
        WHERE s.channel_id = c.id AND s.missing_since IS NULL AND src.enabled = 1) AS present_on
FROM live_visible_channels c
WHERE c.id = @id;

-- name: ListLiveVisibleChannelCategories :many
SELECT cc.channel_id, cc.category
FROM live_channel_categories cc
JOIN live_visible_channels c ON c.id = cc.channel_id
ORDER BY cc.channel_id, cc.category;

-- name: ListLiveVisibleChannelCategoriesOf :many
SELECT cc.category
FROM live_channel_categories cc
JOIN live_visible_channels c ON c.id = cc.channel_id
WHERE cc.channel_id = @channel_id
ORDER BY cc.category;

-- name: GetLiveVisibleChannelLogo :one
SELECT c.id, c.logo_state, c.logo_hash
FROM live_visible_channels c
WHERE c.id = @id;

-- name: ListLiveFavoriteRows :many
-- Every favourite of the profile in its order, invisible channels too: they keep their place at the
-- end and come back with the channel (DR-16, 08 3.2).
SELECT channel_id, position FROM live_favorites WHERE profile_id = @profile_id ORDER BY position, channel_id;

-- name: AddLiveFavorite :exec
-- Idempotent: a channel that is a favourite already keeps its place; a new one goes to the end.
INSERT INTO live_favorites (profile_id, channel_id, position, created_at)
VALUES (@profile_id, @channel_id,
        (SELECT COALESCE(max(f.position) + 1, 0) FROM live_favorites f WHERE f.profile_id = @profile_id), @now)
ON CONFLICT (profile_id, channel_id) DO NOTHING;

-- name: RemoveLiveFavorite :exec
DELETE FROM live_favorites WHERE profile_id = @profile_id AND channel_id = @channel_id;

-- name: SetLiveFavoritePosition :exec
UPDATE live_favorites SET position = @position WHERE profile_id = @profile_id AND channel_id = @channel_id;

-- name: ListLiveRecentVisible :many
-- The visible channels the profile watched last, newest first.
SELECT r.channel_id, r.watched_at
FROM live_recent_channels r
JOIN live_visible_channels c ON c.id = r.channel_id
WHERE r.profile_id = @profile_id
ORDER BY r.watched_at DESC, r.channel_id DESC
LIMIT @lim;

-- name: UpsertLiveRecent :exec
INSERT INTO live_recent_channels (profile_id, channel_id, watched_at)
VALUES (@profile_id, @channel_id, @now)
ON CONFLICT (profile_id, channel_id) DO UPDATE SET watched_at = excluded.watched_at;

-- name: TrimLiveRecent :exec
-- Keeps the newest @keep rows of the profile (DR-15: the last 20).
DELETE FROM live_recent_channels AS t
WHERE t.profile_id = @profile_id
  AND t.channel_id NOT IN (SELECT r.channel_id FROM live_recent_channels r WHERE r.profile_id = @profile_id
                         ORDER BY r.watched_at DESC, r.channel_id DESC LIMIT @keep);

-- name: ClearLiveRecent :exec
DELETE FROM live_recent_channels WHERE profile_id = @profile_id;

-- name: ListLiveVisibleGroups :many
-- The groups the viewers see (stage 1b), in their order; groups are no rights (15 LA-08).
SELECT g.id, g.name FROM live_groups g WHERE g.visible = 1 ORDER BY g.position, g.id;

-- name: ListLiveVisibleGroupMemberships :many
-- The visible groups of every visible channel, in the order of the groups.
SELECT gc.channel_id, gc.group_id
FROM live_group_channels gc
JOIN live_groups g ON g.id = gc.group_id AND g.visible = 1
JOIN live_visible_channels c ON c.id = gc.channel_id
ORDER BY gc.channel_id, g.position, g.id;

-- name: ListLiveVisibleGroupIDsOf :many
SELECT gc.group_id
FROM live_group_channels gc
JOIN live_groups g ON g.id = gc.group_id AND g.visible = 1
JOIN live_visible_channels c ON c.id = gc.channel_id
WHERE gc.channel_id = @channel_id
ORDER BY g.position, g.id;
