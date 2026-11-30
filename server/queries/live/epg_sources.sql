-- EPG sources of live TV and their import runs (package store/liveq, concept 28 stage 2,
-- 07-datenmodell.md 3.5, 09 2 and 3; owner: package live/epg, sources.go, import.go, jobs.go).
-- Times are Unix milliseconds. The address of a url source is url_enc, sealed and bound to its row.

-- name: ListLiveEPGSources :many
SELECT * FROM live_epg_sources ORDER BY position, id;

-- name: GetLiveEPGSource :one
SELECT * FROM live_epg_sources WHERE id = @id;

-- name: ListLiveEPGSourceIDs :many
SELECT id FROM live_epg_sources ORDER BY id;

-- name: NextLiveEPGSourcePosition :one
SELECT CAST(COALESCE(MAX(position) + 1, 0) AS INTEGER) FROM live_epg_sources;

-- name: InsertLiveEPGSource :one
INSERT INTO live_epg_sources (kind, name, position, enabled, url_enc, site, input_source_id, file_sha256, naive_tz,
                              shift_minutes, preferred_lang, every_minutes, next_fetch_at, created_at, updated_at)
VALUES (@kind, @name, @position, @enabled, sqlc.narg('url_enc'), sqlc.narg('site'), sqlc.narg('input_source_id'),
        sqlc.narg('file_sha256'), @naive_tz, @shift_minutes, sqlc.narg('preferred_lang'), sqlc.narg('every_minutes'),
        sqlc.narg('next_fetch_at'), @now, @now)
RETURNING id;

-- name: UpdateLiveEPGSource :exec
-- The settings of updateLiveEpgSource; the address, the file and the validators have their own
-- statements.
UPDATE live_epg_sources
SET name = @name, enabled = @enabled, input_source_id = sqlc.narg('input_source_id'), naive_tz = @naive_tz,
    shift_minutes = @shift_minutes, preferred_lang = sqlc.narg('preferred_lang'), every_minutes = sqlc.narg('every_minutes'),
    next_fetch_at = sqlc.narg('next_fetch_at'), updated_at = @now
WHERE id = @id;

-- name: SetLiveEPGSourceURL :exec
-- A new address forgets the validators of the old one.
UPDATE live_epg_sources
SET url_enc = @url_enc, site = sqlc.narg('site'), etag = NULL, last_modified = NULL, content_sha256 = NULL, updated_at = @now
WHERE id = @id;

-- name: SetLiveEPGSourceFile :exec
UPDATE live_epg_sources SET file_sha256 = @file_sha256, content_sha256 = NULL, updated_at = @now WHERE id = @id;

-- name: SetLiveEPGSourcePosition :exec
UPDATE live_epg_sources SET position = @position, updated_at = @now WHERE id = @id;

-- name: DeleteLiveEPGSource :execrows
DELETE FROM live_epg_sources WHERE id = @id;

-- name: ListDueLiveEPGSources :many
-- livetv.epg.poll: the enabled sources with an interval due before @before (index
-- live_epg_sources_due).
SELECT id, next_fetch_at FROM live_epg_sources
WHERE enabled = 1 AND every_minutes IS NOT NULL AND next_fetch_at IS NOT NULL AND next_fetch_at <= @before
ORDER BY next_fetch_at, id;

-- name: SetLiveEPGSourceRunning :exec
UPDATE live_epg_sources SET state = 'running', state_reason = NULL, last_attempt_at = @now WHERE id = @id;

-- name: EndLiveEPGSourceRun :exec
-- The end of a run: last_success_at moves with an ok or unchanged run only ("Programmdaten vom
-- ...", 09 3.6).
UPDATE live_epg_sources
SET state = @state, state_reason = sqlc.narg('state_reason'),
    last_success_at = CASE WHEN CAST(@success AS INTEGER) = 1 THEN @now ELSE last_success_at END,
    next_fetch_at = sqlc.narg('next_fetch_at')
WHERE id = @id;

-- name: SetLiveEPGSourceValidators :exec
UPDATE live_epg_sources
SET etag = sqlc.narg('etag'), last_modified = sqlc.narg('last_modified'), content_sha256 = sqlc.narg('content_sha256')
WHERE id = @id;

-- name: ClearLiveEPGSourceValidators :exec
-- epg.db was rebuilt: the next run of every source reads its file again.
UPDATE live_epg_sources SET etag = NULL, last_modified = NULL, content_sha256 = NULL;

-- name: RecoverLiveEPGSources :execrows
-- At the start: a run that was running when the server stopped is failed (its job runs again
-- after the lease).
UPDATE live_epg_sources SET state = 'failed', state_reason = 'interrupted' WHERE state = 'running';

-- name: InsertLiveEPGImport :one
INSERT INTO live_epg_imports (source_id, started_at, outcome) VALUES (@source_id, @now, 'running')
RETURNING id;

-- name: EndLiveEPGImport :exec
UPDATE live_epg_imports
SET finished_at = @now, outcome = @outcome, bytes_packed = sqlc.narg('bytes_packed'),
    bytes_unpacked = sqlc.narg('bytes_unpacked'), channels_seen = sqlc.narg('channels_seen'),
    programmes_kept = sqlc.narg('programmes_kept'), counters = @counters, error = sqlc.narg('error'),
    error_offset = sqlc.narg('error_offset')
WHERE id = @id;

-- name: FailRunningLiveEPGImports :execrows
-- A run that never ended (the server stopped, or the job runs again after its lease).
UPDATE live_epg_imports SET outcome = 'failed', error = 'interrupted', finished_at = @now
WHERE outcome = 'running' AND (CAST(@source_id AS INTEGER) = 0 OR source_id = @source_id);

-- name: ListLiveEPGImports :many
SELECT * FROM live_epg_imports WHERE source_id = @source_id ORDER BY started_at DESC, id DESC LIMIT @lim;

-- name: PruneLiveEPGImports :execrows
-- Keep the newest 10 runs of a source (07 3.5).
DELETE FROM live_epg_imports WHERE id IN (
    SELECT i.id FROM live_epg_imports AS i WHERE i.source_id = @source_id
    ORDER BY i.started_at DESC, i.id DESC LIMIT -1 OFFSET 10
);

-- name: ListLiveEPGWanted :many
-- The EPG channels of a source whose programmes the import reads (09 3.4): mapped to at least one
-- enabled channel that is no tombstone.
SELECT DISTINCT e.xmltv_id FROM live_channel_epg AS e
JOIN live_channels AS c ON c.id = e.channel_id
WHERE e.source_id = @source_id AND e.mode IN ('auto', 'manual') AND e.xmltv_id IS NOT NULL
  AND c.enabled = 1 AND c.deleted_at IS NULL AND c.merged_into IS NULL;

-- name: CountLiveEPGMapped :many
-- LiveEpgSource.counts.mapped: the channels mapped to each source.
SELECT CAST(e.source_id AS INTEGER) AS epg_source_id, COUNT(*) AS mapped FROM live_channel_epg AS e
WHERE e.source_id IS NOT NULL GROUP BY e.source_id;

-- name: GetLiveEPGInputSource :one
-- The Xtream source of an xtream EPG source (its name and kind).
SELECT id, kind, name, site FROM live_sources WHERE id = @id;
