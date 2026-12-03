-- The import of a source list (package store/liveq, concept 28, 07-datenmodell.md 7; owner: package
-- live/catalog). Reading and comparing happen before the write transaction; every statement that
-- changes a channel re-reads the locks inside it (RD-03), never the comparison state.

-- name: ListLiveSourceStreamsForImport :many
SELECT id, channel_id, rank, xtream_stream_id, tvg_id, url_fp, name_in_source, name_key, group_in_source,
       number_in_source, tvg_shift_minutes, url_enc, site, scheme, list_user_agent_enc, list_referer_enc,
       logo_url_enc, missing_since
FROM live_channel_streams
WHERE source_id = ?
ORDER BY id;

-- name: ListLiveSourceChannelLocks :many
SELECT l.channel_id, l.field FROM live_channel_locks l
WHERE l.channel_id IN (SELECT s.channel_id FROM live_channel_streams s WHERE s.source_id = ?);

-- name: LiveSourceChannelFavorites :many
SELECT f.channel_id, count(*) AS favorites FROM live_favorites f
WHERE f.channel_id IN (SELECT s.channel_id FROM live_channel_streams s WHERE s.source_id = ?)
GROUP BY f.channel_id;

-- name: ListUsedLiveChannelNumbers :many
SELECT number FROM live_channels WHERE number IS NOT NULL;

-- name: MaxLiveChannelStreamRank :one
SELECT CAST(COALESCE(max(rank), 0) AS INTEGER) AS max_rank FROM live_channel_streams WHERE channel_id = ?;

-- name: InsertLiveChannel :one
INSERT INTO live_channels (name, name_norm, sort_key, number, enabled, disabled_at, logo_state, created_at, updated_at)
VALUES (@name, @name_norm, @sort_key, sqlc.narg('number'), @enabled, sqlc.narg('disabled_at'), @logo_state, @now, @now)
RETURNING id;

-- name: InsertLiveChannelStream :one
-- Encrypted values follow with SetLiveChannelStreamSecrets; an address stands as 'v0:' until then.
INSERT INTO live_channel_streams (
    channel_id, source_id, rank, xtream_stream_id, tvg_id, url_fp, name_in_source, name_key,
    group_in_source, number_in_source, tvg_shift_minutes, url_enc, site, scheme, list_user_agent_enc,
    list_referer_enc, logo_url_enc, state, state_since, seen_at, created_at, updated_at)
VALUES (
    @channel_id, @source_id, @rank, sqlc.narg('xtream_stream_id'), sqlc.narg('tvg_id'), sqlc.narg('url_fp'),
    @name_in_source, @name_key, sqlc.narg('group_in_source'), sqlc.narg('number_in_source'),
    sqlc.narg('tvg_shift_minutes'), sqlc.narg('url_enc'), sqlc.narg('site'), @scheme,
    sqlc.narg('list_user_agent_enc'), sqlc.narg('list_referer_enc'), sqlc.narg('logo_url_enc'), @state, @now,
    @now, @now, @now)
RETURNING id;

-- name: SetLiveChannelStreamSecrets :exec
-- The values of a new row, bound to its id once the insert gave it (07 6.2).
UPDATE live_channel_streams
SET url_enc = sqlc.narg('url_enc'), list_user_agent_enc = sqlc.narg('list_user_agent_enc'),
    list_referer_enc = sqlc.narg('list_referer_enc'), logo_url_enc = sqlc.narg('logo_url_enc')
WHERE id = @id;

-- name: ReleaseLiveStreamXtreamID :exec
-- First half of a renumbering by the provider (stream ids swapped between two entries): the unique
-- index (source_id, xtream_stream_id) would refuse the second update, so the id is let go first.
UPDATE live_channel_streams SET xtream_stream_id = NULL, url_enc = 'v0:' WHERE id = ?;

-- name: UpdateLiveChannelStreamFromImport :exec
UPDATE live_channel_streams
SET xtream_stream_id = sqlc.narg('xtream_stream_id'), tvg_id = sqlc.narg('tvg_id'), url_fp = sqlc.narg('url_fp'),
    name_in_source = @name_in_source, name_key = @name_key, group_in_source = sqlc.narg('group_in_source'),
    number_in_source = sqlc.narg('number_in_source'), tvg_shift_minutes = sqlc.narg('tvg_shift_minutes'),
    url_enc = sqlc.narg('url_enc'), site = sqlc.narg('site'), scheme = @scheme,
    list_user_agent_enc = sqlc.narg('list_user_agent_enc'), list_referer_enc = sqlc.narg('list_referer_enc'),
    logo_url_enc = sqlc.narg('logo_url_enc'),
    state = CASE WHEN CAST(@local_not_allowed AS INTEGER) = 1 THEN 'local_not_allowed'
                 WHEN state = 'local_not_allowed' THEN 'unknown' ELSE state END,
    state_since = CASE WHEN (CAST(@local_not_allowed AS INTEGER) = 1) <> (state = 'local_not_allowed') THEN @now
                       ELSE state_since END,
    missing_since = NULL, seen_at = @now, updated_at = @now
WHERE id = @id;

-- name: ReappearLiveChannelStream :exec
UPDATE live_channel_streams SET missing_since = NULL, seen_at = @now, updated_at = @now
WHERE id = @id AND missing_since IS NOT NULL;

-- name: MarkLiveChannelStreamMissing :exec
UPDATE live_channel_streams SET missing_since = @now, updated_at = @now WHERE id = @id AND missing_since IS NULL;

-- name: TouchLiveSourceStreams :exec
UPDATE live_channel_streams SET seen_at = @now WHERE source_id = @source_id AND missing_since IS NULL;

-- name: FollowLiveChannelName :exec
-- Without a lock the channel takes the name of its first present source entry (07 7.2).
UPDATE live_channels
SET name = @name, name_norm = @name_norm, sort_key = @sort_key, updated_at = @now
WHERE live_channels.id = @channel_id AND live_channels.name <> @name AND live_channels.deleted_at IS NULL
  AND NOT EXISTS (SELECT 1 FROM live_channel_locks l WHERE l.channel_id = @channel_id AND l.field = 'name')
  AND (SELECT s.id FROM live_channel_streams s
       WHERE s.channel_id = @channel_id AND s.missing_since IS NULL ORDER BY s.rank, s.id LIMIT 1) = @stream_id;

-- name: QueueLiveChannelLogo :exec
-- The logo of the source changed: fetch it again, unless the administrator keeps his own (07 7.2).
UPDATE live_channels SET logo_state = 'queued', updated_at = @now
WHERE live_channels.id = @channel_id AND live_channels.logo_mode = 'source' AND live_channels.deleted_at IS NULL
  AND NOT EXISTS (SELECT 1 FROM live_channel_locks l WHERE l.channel_id = @channel_id AND l.field = 'logo')
  AND (SELECT s.id FROM live_channel_streams s
       WHERE s.channel_id = @channel_id AND s.missing_since IS NULL ORDER BY s.rank, s.id LIMIT 1) = @stream_id;

-- name: MarkLiveSourceChannelsMissing :exec
-- A channel is missing once all its source entries are (03 DR-16); it is never deleted by an import.
UPDATE live_channels SET missing_since = @now, updated_at = @now
WHERE missing_since IS NULL AND deleted_at IS NULL
  AND id IN (SELECT s.channel_id FROM live_channel_streams s WHERE s.source_id = @source_id)
  AND NOT EXISTS (SELECT 1 FROM live_channel_streams s WHERE s.channel_id = live_channels.id AND s.missing_since IS NULL);

-- name: ClearLiveSourceChannelsMissing :many
-- A missing channel is back once one of its source entries is. Stage 6: the enabled ones are visible
-- again (11 2.1, the channel is visible again), the import tells them after its commit.
UPDATE live_channels SET missing_since = NULL, updated_at = @now
WHERE missing_since IS NOT NULL AND deleted_at IS NULL
  AND id IN (SELECT s.channel_id FROM live_channel_streams s WHERE s.source_id = @source_id AND s.missing_since IS NULL)
RETURNING id, enabled;

-- name: InsertLiveSourceImport :one
INSERT INTO live_source_imports (source_id, trigger, started_at, outcome)
VALUES (sqlc.narg('source_id'), @trigger, @now, @outcome)
RETURNING id;

-- name: FinishLiveSourceImportRun :exec
UPDATE live_source_imports
SET finished_at = @now, outcome = @outcome, entries_seen = sqlc.narg('entries_seen'), counters = @counters,
    error = sqlc.narg('error'), error_line = sqlc.narg('error_line')
WHERE id = @id;

-- name: InsertLiveSourceImportItem :exec
INSERT INTO live_source_import_items (import_id, seq, kind, channel_id, stream_id, entry_name, line, detail)
VALUES (@import_id, @seq, @kind, sqlc.narg('channel_id'), sqlc.narg('stream_id'), sqlc.narg('entry_name'),
        sqlc.narg('line'), sqlc.narg('detail'));

-- name: SetLiveSourceImportItemExcluded :exec
UPDATE live_source_import_items SET excluded = 1 WHERE import_id = @import_id AND seq = @seq;

-- name: DeleteOlderLiveSourceImportItems :exec
-- Entries exist only for the last run of a source (07 3.2, S-9).
DELETE FROM live_source_import_items
WHERE import_id IN (SELECT i.id FROM live_source_imports i WHERE i.source_id = @source_id AND i.id <> @keep_id
                    AND i.outcome <> 'preview');

-- name: PruneLiveSourceImports :exec
-- The last 10 runs of a source stay (08 3.7).
DELETE FROM live_source_imports
WHERE live_source_imports.source_id = @source_id AND live_source_imports.outcome <> 'preview'
  AND live_source_imports.id NOT IN (SELECT i.id FROM live_source_imports i WHERE i.source_id = @source_id AND i.outcome <> 'preview'
                 ORDER BY i.started_at DESC, i.id DESC LIMIT 10);

-- name: DeleteLiveSourceImport :exec
DELETE FROM live_source_imports WHERE id = ?;

-- name: ClaimLiveSourcePreview :execrows
-- A create takes the preview of its test inside its own transaction: a preview serves one source,
-- an expired or used one none (LA-03 step 6).
UPDATE live_source_imports SET source_id = @source_id
WHERE id = @id AND outcome = 'preview' AND source_id IS NULL AND started_at >= @since;

-- name: DeleteExpiredLivePreviews :many
-- A preview run stays 1 hour (07 3.2, 08 3.7).
DELETE FROM live_source_imports WHERE outcome = 'preview' AND started_at < @before RETURNING id;

-- name: FailRunningLiveImports :exec
UPDATE live_source_imports SET outcome = 'failed', error = 'interrupted', finished_at = @now WHERE outcome = 'running';

-- name: ListLiveSourceImports :many
SELECT * FROM live_source_imports WHERE source_id = @source_id AND outcome <> 'preview'
ORDER BY started_at DESC, id DESC LIMIT 10;

-- name: GetLiveSourceImport :one
SELECT * FROM live_source_imports WHERE id = ?;

-- name: ListLiveSourceImportItems :many
SELECT * FROM live_source_import_items
WHERE import_id = @import_id AND (CAST(@kinds AS TEXT) = '[]' OR kind IN (SELECT value FROM json_each(@kinds)))
ORDER BY seq
LIMIT @lim OFFSET @off;

-- name: CountLiveSourceImportItems :one
SELECT count(*) FROM live_source_import_items
WHERE import_id = @import_id AND (CAST(@kinds AS TEXT) = '[]' OR kind IN (SELECT value FROM json_each(@kinds)));

-- name: ListLiveSourceStreamSites :many
-- The site (scheme, host, port; no secret) and state of every entry of a source: when the fixed
-- targets of the source change, the service sets local_not_allowed anew from the site, without
-- decrypting an address (concept 28 stage H, 12 4.5).
SELECT id, site, scheme, xtream_stream_id, state FROM live_channel_streams WHERE source_id = ? ORDER BY id;

-- name: SetLiveChannelStreamLocal :exec
-- An entry enters or leaves local_not_allowed after a change of the fixed targets of its source.
UPDATE live_channel_streams
SET state = CASE WHEN CAST(@local_not_allowed AS INTEGER) = 1 THEN 'local_not_allowed'
                 WHEN state = 'local_not_allowed' THEN 'unknown' ELSE state END,
    state_since = CASE WHEN (CAST(@local_not_allowed AS INTEGER) = 1) <> (state = 'local_not_allowed') THEN @now
                       ELSE state_since END,
    updated_at = @now
WHERE id = @id;

-- name: ListLiveSourceLocalSites :many
-- The present entries of a source that point to the home network outside its fixed targets, per
-- site, for the summary rows per network and port (LiveSource.localNotAllowed, 12 4.5).
SELECT site, scheme, count(*) AS entries
FROM live_channel_streams
WHERE source_id = ? AND state = 'local_not_allowed' AND missing_since IS NULL AND site IS NOT NULL
GROUP BY site, scheme;
