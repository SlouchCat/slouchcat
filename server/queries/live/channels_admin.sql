-- The administration of channels (package store/liveq, concept 28, 07-datenmodell.md 3.3, 7.2, 10.4;
-- 15 LA-05, LA-06; owner: package live/catalog). Every hand change sets a lock in
-- live_channel_locks, which the import never overwrites. The table of LA-05 is read in three
-- static queries and filtered in memory (10 000 channels, administrators only).

-- name: ListAdminLiveChannelRows :many
SELECT id, name, sort_key, number, country, language, enabled, disabled_at, missing_since, logo_hash,
       logo_state, created_at, updated_at, strategy, schedule_id
FROM live_channels
WHERE deleted_at IS NULL;

-- name: ListAdminLiveChannelStreams :many
SELECT s.id, s.channel_id, s.source_id, s.rank, s.name_in_source, s.group_in_source, s.site, s.scheme,
       s.format, s.state, s.state_since, s.last_error, s.missing_since, src.name AS source_name, src.enabled AS source_enabled,
       CAST(COALESCE(s.url_enc, '') GLOB 'v0:*' OR COALESCE(s.list_user_agent_enc, '') GLOB 'v0:*'
            OR COALESCE(s.list_referer_enc, '') GLOB 'v0:*' AS INTEGER) AS no_value
FROM live_channel_streams s
JOIN live_sources src ON src.id = s.source_id
ORDER BY s.channel_id, s.rank, s.id;

-- name: ListAllLiveChannelCategories :many
SELECT channel_id, category FROM live_channel_categories ORDER BY channel_id, category;

-- name: GetLiveChannel :one
SELECT * FROM live_channels WHERE id = ? AND deleted_at IS NULL;

-- name: ListLiveChannelStreamsAdmin :many
SELECT s.id, s.channel_id, s.source_id, s.rank, s.name_in_source, s.group_in_source, s.site, s.scheme,
       s.format, s.state, s.state_since, s.last_error, s.missing_since, s.params, s.params_at,
       src.name AS source_name, src.enabled AS source_enabled,
       CAST(COALESCE(s.url_enc, '') GLOB 'v0:*' OR COALESCE(s.list_user_agent_enc, '') GLOB 'v0:*'
            OR COALESCE(s.list_referer_enc, '') GLOB 'v0:*' AS INTEGER) AS no_value
FROM live_channel_streams s
JOIN live_sources src ON src.id = s.source_id
WHERE s.channel_id = ?
ORDER BY s.rank, s.id;

-- name: ListLiveChannelCategories :many
SELECT category FROM live_channel_categories WHERE channel_id = ? ORDER BY category;

-- name: ListLiveChannelLocks :many
SELECT field FROM live_channel_locks WHERE channel_id = ? ORDER BY field;

-- name: CountLiveChannelFavorites :one
SELECT count(*) FROM live_favorites WHERE channel_id = ?;

-- name: CountLiveChannelRules :one
-- Stage 6 (LA-06, X-5): the recording rules of all profiles on the channel, a number only; a series
-- on all channels has no channel.
SELECT count(*) FROM live_recording_rules WHERE channel_id = ?;

-- name: LockLiveChannelField :exec
INSERT INTO live_channel_locks (channel_id, field, locked_at) VALUES (@channel_id, @field, @now)
ON CONFLICT (channel_id, field) DO NOTHING;

-- name: UnlockLiveChannelField :exec
DELETE FROM live_channel_locks WHERE channel_id = @channel_id AND field = @field;

-- name: LiveChannelNumberTaken :one
SELECT EXISTS (SELECT 1 FROM live_channels WHERE number = @number AND id <> @channel_id) AS taken;

-- name: UpdateLiveChannelAdmin :exec
-- One hand change of LA-06; the caller passes every field (the current value where unchanged).
UPDATE live_channels
SET name = @name, name_norm = @name_norm, sort_key = @sort_key, number = sqlc.narg('number'),
    country = sqlc.narg('country'), language = sqlc.narg('language'), enabled = @enabled,
    disabled_at = sqlc.narg('disabled_at'), no_audio = @no_audio, no_video = @no_video,
    logo_mode = @logo_mode, logo_url_enc = sqlc.narg('logo_url_enc'), logo_state = @logo_state,
    updated_at = @now
WHERE id = @id AND deleted_at IS NULL;

-- name: SetLiveChannelStrategy :exec
-- The reception strategy of LA-06 "Empfang" (stage 3): NULL follows the default ("Standard"),
-- schedule_id only with 'scheduled' (CHECK of migration 00096). The import never writes it, so it
-- takes no lock.
UPDATE live_channels SET strategy = sqlc.narg('strategy'), schedule_id = sqlc.narg('schedule_id'), updated_at = @now
WHERE id = @id AND deleted_at IS NULL;

-- name: FirstLiveChannelStreamName :one
-- The name of the source entry with rank 1 ("back to the name of the source", 07 7.2).
SELECT name_in_source FROM live_channel_streams WHERE channel_id = ? ORDER BY rank, id LIMIT 1;

-- name: DeleteLiveChannelCategories :exec
DELETE FROM live_channel_categories WHERE channel_id = ?;

-- name: InsertLiveChannelCategory :exec
INSERT INTO live_channel_categories (channel_id, category) VALUES (@channel_id, @category);

-- name: SetLiveChannelStreamRank :exec
UPDATE live_channel_streams SET rank = @rank, updated_at = @now WHERE id = @id AND channel_id = @channel_id;

-- name: ListLiveChannelStreamIDs :many
SELECT id FROM live_channel_streams WHERE channel_id = ? ORDER BY rank, id;

-- name: CountLiveChannelPresentStreams :one
SELECT count(*) FROM live_channel_streams WHERE channel_id = ? AND missing_since IS NULL;

-- name: DeleteLiveChannelFavorites :exec
DELETE FROM live_favorites WHERE channel_id = ?;

-- name: DeleteLiveChannelRecent :exec
DELETE FROM live_recent_channels WHERE channel_id = ?;

-- name: DeleteLiveChannelLocks :exec
DELETE FROM live_channel_locks WHERE channel_id = ?;

-- name: DeleteLiveChannelStreams :exec
DELETE FROM live_channel_streams WHERE channel_id = ?;

-- name: TombstoneLiveChannel :execrows
-- The tombstone of a deleted channel (07 10.4): the row stays for references from sessions and
-- the diagnosis; number, logo, secrets and the reception strategy go (stage 3: a tombstone holds no
-- schedule and is never received).
UPDATE live_channels
SET deleted_at = @now, number = NULL, disabled_at = COALESCE(disabled_at, @now), enabled = 0,
    logo_mode = 'source', logo_url_enc = NULL, logo_state = 'none', logo_hash = NULL, strategy = NULL,
    schedule_id = NULL, updated_at = @now
WHERE id = @id AND deleted_at IS NULL;

-- name: ListQueuedLiveLogos :many
-- The logos the job livetv.logo.fetch loads next: the own address of the administrator or the
-- logo of the first present source entry.
SELECT c.id, c.logo_mode, c.logo_url_enc,
       CAST(COALESCE((SELECT s.id FROM live_channel_streams s WHERE s.channel_id = c.id AND s.missing_since IS NULL
                      ORDER BY s.rank, s.id LIMIT 1), 0) AS INTEGER) AS stream_id
FROM live_channels c
WHERE c.logo_state = 'queued' AND c.deleted_at IS NULL
ORDER BY c.id
LIMIT @lim;

-- name: GetLiveChannelStreamLogo :one
SELECT logo_url_enc FROM live_channel_streams WHERE id = ?;

-- name: SetLiveChannelLogo :exec
UPDATE live_channels SET logo_state = @logo_state, logo_hash = sqlc.narg('logo_hash'), logo_tried_at = @now
WHERE id = @id;

-- name: CountQueuedLiveLogos :one
SELECT count(*) FROM live_channels WHERE logo_state = 'queued' AND deleted_at IS NULL;

-- Bulk actions of the BulkBar (LA-05, stage 1b): one statement per batch of at most 500 channels,
-- every batch of a request in one transaction. Each returns the channels it changed.

-- name: BulkSetLiveChannelEnabled :many
UPDATE live_channels
SET enabled = @enabled, disabled_at = CASE WHEN @enabled = 1 THEN NULL ELSE @now END, updated_at = @now
WHERE id IN (sqlc.slice('ids')) AND deleted_at IS NULL AND enabled <> @enabled
RETURNING id;

-- name: BulkSetLiveChannelCountry :many
UPDATE live_channels SET country = sqlc.narg('country'), updated_at = @now
WHERE id IN (sqlc.slice('ids')) AND deleted_at IS NULL AND country IS NOT sqlc.narg('country')
RETURNING id;

-- name: BulkSetLiveChannelLanguage :many
UPDATE live_channels SET language = sqlc.narg('language'), updated_at = @now
WHERE id IN (sqlc.slice('ids')) AND deleted_at IS NULL AND language IS NOT sqlc.narg('language')
RETURNING id;

-- name: BulkAddLiveChannelCategory :many
INSERT INTO live_channel_categories (channel_id, category)
SELECT c.id, @category FROM live_channels c WHERE c.id IN (sqlc.slice('ids')) AND c.deleted_at IS NULL
ON CONFLICT (channel_id, category) DO NOTHING
RETURNING channel_id;

-- name: BulkRemoveLiveChannelCategory :many
DELETE FROM live_channel_categories WHERE category = @category AND channel_id IN (sqlc.slice('ids'))
RETURNING channel_id;

-- name: BulkSetLiveChannelStrategy :many
-- set_strategy (stage 3, contract 1.50.0): NULL is "Standard", schedule_id only with 'scheduled'.
UPDATE live_channels SET strategy = sqlc.narg('strategy'), schedule_id = sqlc.narg('schedule_id'), updated_at = @now
WHERE id IN (sqlc.slice('ids')) AND deleted_at IS NULL
  AND (strategy IS NOT sqlc.narg('strategy') OR schedule_id IS NOT sqlc.narg('schedule_id'))
RETURNING id;

-- name: BulkLockLiveChannelField :exec
INSERT INTO live_channel_locks (channel_id, field, locked_at)
SELECT c.id, @field, @now FROM live_channels c WHERE c.id IN (sqlc.slice('ids')) AND c.deleted_at IS NULL
ON CONFLICT (channel_id, field) DO NOTHING;

-- name: SetLiveChannelNumber :exec
-- One step of assign_numbers: every changing number is cleared first, then set (two phases in
-- one transaction, so a swap of 1 and 2 never meets the unique index).
UPDATE live_channels SET updated_at = @now, number = sqlc.narg('num') WHERE id = @id AND deleted_at IS NULL;

-- name: ListLiveChannelNumbers :many
-- Every number with its channel, read in the transaction of assign_numbers.
SELECT id, CAST(number AS INTEGER) AS number FROM live_channels WHERE number IS NOT NULL;
