-- Live TV sources (package store/liveq, concept 28, 07-datenmodell.md 3.2, 6, 10.3; owner: package
-- live/catalog). Every *_enc column holds a value of secrets.Keyring.EncryptBound ('v2:') bound to
-- its row, or the placeholder 'v0:' of a backup without secrets. Times are Unix milliseconds.

-- name: ListLiveSources :many
SELECT * FROM live_sources ORDER BY name COLLATE NOCASE, id;

-- name: GetLiveSource :one
SELECT * FROM live_sources WHERE id = ?;

-- name: InsertLiveSource :one
-- The encrypted values follow with SetLiveSourceSecrets in the same transaction, once the row id
-- they are bound to exists; until then the columns hold the placeholder 'v0:'.
INSERT INTO live_sources (kind, name, enabled, url_enc, site, username_enc, password_enc, file_sha256,
                          new_enabled, take_groups, take_numbers, preload_enabled, created_at, updated_at)
VALUES (@kind, @name, @enabled, sqlc.narg('url_enc'), sqlc.narg('site'), sqlc.narg('username_enc'),
        sqlc.narg('password_enc'), sqlc.narg('file_sha256'), @new_enabled, @take_groups, @take_numbers,
        @preload_enabled, @now, @now)
RETURNING id;

-- name: SetLiveSourceSecrets :exec
UPDATE live_sources
SET url_enc = sqlc.narg('url_enc'), site = sqlc.narg('site'), username_enc = sqlc.narg('username_enc'),
    password_enc = sqlc.narg('password_enc'), user_agent_enc = sqlc.narg('user_agent_enc'),
    host_mismatch = 0, etag = NULL, last_modified = NULL, content_sha256 = NULL, updated_at = @now,
    -- the access is entered again: the code of a run without it no longer applies
    import_error = CASE WHEN import_error = 'access_missing' THEN NULL ELSE import_error END
WHERE id = @id;

-- name: BumpLiveSourceRules :one
-- +1 with every change of address, credentials, headers or origins, in the same transaction
-- (04 5.3, 07 10.3, SM-47).
UPDATE live_sources SET rules_rev = rules_rev + 1, updated_at = @now WHERE id = @id RETURNING rules_rev;

-- name: SetLiveSourceSettings :exec
-- preload_enabled: "Vorladen fuer Sender dieser Quelle" (stage 3, E-28-02 (b)), only a switch.
UPDATE live_sources
SET name = @name, enabled = @enabled, new_enabled = @new_enabled, take_groups = @take_groups,
    take_numbers = @take_numbers, preload_enabled = @preload_enabled, updated_at = @now
WHERE id = @id;

-- name: SetLiveSourceFile :exec
UPDATE live_sources
SET file_sha256 = @file_sha256, etag = NULL, last_modified = NULL, content_sha256 = NULL, updated_at = @now
WHERE id = @id;

-- name: SetLiveSourceHostMismatch :exec
UPDATE live_sources SET host_mismatch = @host_mismatch WHERE id = @id AND host_mismatch <> @host_mismatch;

-- name: DeleteLiveSource :execrows
DELETE FROM live_sources WHERE id = ?;

-- name: StartLiveSourceImport :execrows
-- A conditional update (07 8.3): two refreshes at once give one run.
UPDATE live_sources SET import_state = 'running' WHERE id = ? AND import_state <> 'running';

-- name: FinishLiveSourceImport :exec
UPDATE live_sources
SET import_state = @state, import_error = sqlc.narg('error'), last_import_at = @now,
    last_success_at = CASE WHEN @state = 'ok' OR @state = 'unchanged' THEN @now ELSE last_success_at END
WHERE id = @id;

-- name: SetLiveSourceValidators :exec
-- The conditional fetch (07 7.3 step 1): ETag, Last-Modified and the checksum of the last list read.
UPDATE live_sources
SET etag = sqlc.narg('etag'), last_modified = sqlc.narg('last_modified'), content_sha256 = sqlc.narg('content_sha256')
WHERE id = @id;

-- name: ResetRunningLiveSources :exec
-- After a restart no import runs (07 8.4): the run is failed and repeated by hand.
UPDATE live_sources SET import_state = 'failed', import_error = 'interrupted' WHERE import_state = 'running';

-- name: ListLiveSourceHeaders :many
SELECT * FROM live_source_headers WHERE source_id = ? ORDER BY position, name;

-- name: ListAllLiveSourceHeaders :many
SELECT source_id, name FROM live_source_headers ORDER BY source_id, position, name;

-- name: ListLiveSourceHeaderValues :many
-- Every encrypted header value (catalog.SourcesWithoutAccess: can all of them be read?).
SELECT source_id, name, value_enc FROM live_source_headers ORDER BY source_id, position, name;

-- name: DeleteLiveSourceHeaders :exec
DELETE FROM live_source_headers WHERE source_id = ?;

-- name: InsertLiveSourceHeader :exec
INSERT INTO live_source_headers (source_id, name, value_enc, position) VALUES (@source_id, @name, @value_enc, @position);

-- name: ListLiveSourceOrigins :many
SELECT * FROM live_source_origins WHERE source_id = ? ORDER BY created_at, origin;

-- name: ListAllLiveSourceOrigins :many
SELECT source_id, origin FROM live_source_origins ORDER BY source_id, created_at, origin;

-- name: DeleteLiveSourceOrigins :exec
DELETE FROM live_source_origins WHERE source_id = ?;

-- name: InsertLiveSourceOrigin :exec
INSERT INTO live_source_origins (source_id, origin, added_by, created_at) VALUES (@source_id, @origin, @added_by, @now);

-- name: LiveSourceChannelCounts :many
-- Numbers of LA-02 per source: channels, active, missing, groups of the list (the groups the source
-- delivers, live_groups, stage 1b); offered: visible channels with a present entry of the source, the
-- denominator of source_not_permitted (stage 3, ListLiveNotPermittedChannels).
SELECT s.source_id,
       count(DISTINCT s.channel_id) AS channels,
       count(DISTINCT CASE WHEN c.enabled = 1 AND c.missing_since IS NULL THEN c.id END) AS active,
       count(DISTINCT CASE WHEN c.missing_since IS NOT NULL THEN c.id END) AS missing,
       count(DISTINCT CASE WHEN c.enabled = 1 AND c.missing_since IS NULL AND s.missing_since IS NULL
             THEN c.id END) AS offered,
       (SELECT count(*) FROM live_groups g WHERE g.source_id = s.source_id) AS group_count
FROM live_channel_streams s
JOIN live_channels c ON c.id = s.channel_id
WHERE c.deleted_at IS NULL
GROUP BY s.source_id;

-- name: ListLiveNotPermittedChannels :many
-- The one rule for every count of not_permitted (contract 1.50.0): the visible channels (enabled,
-- not missing, not deleted) the viewers see as not_permitted, because every entry that counts is
-- local_not_allowed (model.LiveHealthOf; no_access as in viewer.sql), each with every source it has
-- such an entry of. Per source the rows count; the overview counts each channel once.
WITH counted AS (
    SELECT s.channel_id, s.source_id, s.state
    FROM live_channel_streams s JOIN live_sources src ON src.id = s.source_id
    WHERE s.missing_since IS NULL AND src.enabled = 1
      AND s.source_id NOT IN (SELECT j.value FROM json_each(CAST(@no_access AS TEXT)) j)
      AND COALESCE(s.url_enc, '') NOT GLOB 'v0:*' AND COALESCE(s.list_user_agent_enc, '') NOT GLOB 'v0:*'
      AND COALESCE(s.list_referer_enc, '') NOT GLOB 'v0:*'
)
SELECT DISTINCT n.channel_id, n.source_id
FROM counted n
JOIN live_visible_channels c ON c.id = n.channel_id
WHERE n.channel_id IN (SELECT o.channel_id FROM counted o
                       GROUP BY o.channel_id HAVING sum(o.state <> 'local_not_allowed') = 0)
ORDER BY n.channel_id, n.source_id;

-- name: ListLiveSourceOrphans :many
-- The channels whose every source entry comes from this source (S-6, the removal question).
SELECT DISTINCT s.channel_id
FROM live_channel_streams s
JOIN live_channels c ON c.id = s.channel_id
WHERE s.source_id = @source_id AND c.deleted_at IS NULL
  AND NOT EXISTS (SELECT 1 FROM live_channel_streams o WHERE o.channel_id = s.channel_id AND o.source_id <> @source_id);

-- name: CountLiveSourceOrphanFavorites :one
SELECT count(*) FROM live_favorites f
WHERE f.channel_id IN (
    SELECT s.channel_id FROM live_channel_streams s
    WHERE s.source_id = @source_id
      AND NOT EXISTS (SELECT 1 FROM live_channel_streams o WHERE o.channel_id = s.channel_id AND o.source_id <> @source_id));

-- name: DisableLiveSourceOrphans :exec
-- Removing a source, choice "keep" (07 10.3): its orphaned channels stay, disabled, with favourites.
UPDATE live_channels
SET disabled_at = COALESCE(disabled_at, @now), enabled = 0, updated_at = @now
WHERE live_channels.deleted_at IS NULL AND live_channels.id IN (
    SELECT s.channel_id FROM live_channel_streams s
    WHERE s.source_id = @source_id
      AND NOT EXISTS (SELECT 1 FROM live_channel_streams o WHERE o.channel_id = s.channel_id AND o.source_id <> @source_id));

-- name: ListLiveChannelStreamTargets :many
-- What a receiver needs to connect a channel (package live): its present source entries in rank
-- order with the encrypted values and the rule version of their source. Decrypted only in memory.
SELECT s.id, s.source_id, s.rank, s.xtream_stream_id, s.url_enc, s.site, s.scheme, s.state,
       s.list_user_agent_enc, s.list_referer_enc,
       src.kind AS source_kind, src.enabled AS source_enabled, src.url_enc AS source_url_enc,
       src.username_enc, src.password_enc, src.user_agent_enc, src.rules_rev, src.access_state,
       src.listen_interface
FROM live_channel_streams s
JOIN live_sources src ON src.id = s.source_id
WHERE s.channel_id = ? AND s.missing_since IS NULL
ORDER BY s.rank, s.id;

-- name: GetLiveChannelStreamTarget :one
SELECT s.id, s.channel_id, s.source_id, s.rank, s.xtream_stream_id, s.url_enc, s.site, s.scheme, s.state,
       s.list_user_agent_enc, s.list_referer_enc,
       src.kind AS source_kind, src.enabled AS source_enabled, src.url_enc AS source_url_enc,
       src.username_enc, src.password_enc, src.user_agent_enc, src.rules_rev, src.access_state,
       src.listen_interface
FROM live_channel_streams s
JOIN live_sources src ON src.id = s.source_id
WHERE s.id = ?;

-- name: GetLiveAccountEmail :one
-- The administrator of a confirmed or revoked fixed target, for the log of the administration
-- (SM-41, AK-L-270).
SELECT email FROM accounts WHERE id = ?;
