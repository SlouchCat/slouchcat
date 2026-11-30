-- The stream management of live TV (package store/liveq, concept 28, 04 section 5, 07 3.8; owner:
-- package live, live.Service): the diagnosis log live_stream_events (7 days, at most 50,000 rows),
-- the access state "Zugang pruefen" (check) of a source and the reads of getLiveDiagnostics and
-- listLiveEvents. channel_id, stream_id and source_id are plain numbers without foreign keys
-- (RD-04, S-10); detail holds codes, numbers and a host, never an address, a path, a query or a
-- credential. Times are Unix milliseconds.

-- name: InsertLiveStreamEvent :exec
INSERT INTO live_stream_events (at, channel_id, stream_id, source_id, kind, code, detail)
VALUES (@at, sqlc.narg('channel_id'), sqlc.narg('stream_id'), sqlc.narg('source_id'), @kind,
        sqlc.narg('code'), sqlc.narg('detail'));

-- name: PruneLiveStreamEventsBefore :execrows
DELETE FROM live_stream_events WHERE at < @before;

-- name: PruneLiveStreamEventsOver :execrows
-- Keeps the newest keep rows.
DELETE FROM live_stream_events
WHERE id <= (SELECT e.id FROM live_stream_events e ORDER BY e.id DESC LIMIT 1 OFFSET @keep);

-- name: ListLiveStreamEvents :many
-- One page of the log, newest first. channel_id and source_id 0 = any; kinds is a JSON array, [] = any kind.
SELECT e.id, e.at, e.channel_id, e.source_id, e.kind, e.code, e.detail,
       CAST(coalesce(c.name, '') AS TEXT) AS channel_name, CAST(coalesce(s.name, '') AS TEXT) AS source_name
FROM live_stream_events e
LEFT JOIN live_channels c ON c.id = e.channel_id
LEFT JOIN live_sources s ON s.id = e.source_id
WHERE (CAST(@channel_id AS INTEGER) = 0 OR e.channel_id = @channel_id)
  AND (CAST(@source_id AS INTEGER) = 0 OR e.source_id = @source_id)
  AND e.at >= @from_at AND e.at < @to_at
  AND (CAST(@kinds AS TEXT) = '[]' OR e.kind IN (SELECT value FROM json_each(@kinds)))
ORDER BY e.at DESC, e.id DESC
LIMIT @lim OFFSET @off;

-- name: CountLiveStreamEvents :one
SELECT count(*) FROM live_stream_events e
WHERE (CAST(@channel_id AS INTEGER) = 0 OR e.channel_id = @channel_id)
  AND (CAST(@source_id AS INTEGER) = 0 OR e.source_id = @source_id)
  AND e.at >= @from_at AND e.at < @to_at
  AND (CAST(@kinds AS TEXT) = '[]' OR e.kind IN (SELECT value FROM json_each(@kinds)));

-- name: ListLiveOutageEvents :many
-- Outages, reconnects and switches to another source entry (stage 3) since the given time for the
-- 7 days of the diagnosis (LA-13).
SELECT e.at, e.channel_id, e.kind, e.code
FROM live_stream_events e
WHERE e.at >= @since AND e.kind IN ('disturbed', 'reconnect', 'source_switched')
ORDER BY e.at;

-- name: ListLiveChannelLastErrors :many
-- The last error code per channel since the given time.
SELECT e.channel_id, CAST(e.code AS TEXT) AS code
FROM live_stream_events e
WHERE e.at >= @since AND e.code IS NOT NULL AND e.channel_id IS NOT NULL
  AND e.id = (SELECT max(x.id) FROM live_stream_events x
              WHERE x.channel_id = e.channel_id AND x.code IS NOT NULL AND x.at >= @since);

-- name: ListLiveChannelNames :many
SELECT id, name FROM live_channels WHERE id IN (sqlc.slice('ids'));

-- name: ListLiveSourceAccess :many
-- The access state and the switch preload (stage 3) of every source for the diagnosis.
SELECT id, name, access_state, access_retry_at, preload_enabled FROM live_sources ORDER BY name, id;

-- name: GetLiveAlertNames :one
-- The names a report of the reception to the administrators gives (stage 3): the channel and,
-- with a source id other than 0, the source; empty when it is gone.
SELECT CAST(coalesce((SELECT c.name FROM live_channels c WHERE c.id = @channel_id), '') AS TEXT) AS channel_name,
       CAST(coalesce((SELECT s.name FROM live_sources s WHERE s.id = @source_id), '') AS TEXT) AS source_name;

-- name: SetLiveSourceAccessCheck :execrows
-- "Zugang pruefen" (check): a quarantine with a next attempt (04 5.3, 14.1). Only the current rule revision.
UPDATE live_sources
SET access_state = 'check', access_since = coalesce(access_since, @now), access_retry_at = @retry_at
WHERE id = @id AND rules_rev = @rules_rev;

-- name: ClearLiveSourceAccess :execrows
UPDATE live_sources SET access_state = 'ok', access_since = NULL, access_retry_at = NULL
WHERE id = @id AND access_state = 'check';

-- name: GetLiveChannelForStream :one
-- What the stream management needs of a channel: visible = enabled, not missing, not deleted (the
-- rule of live_visible_channels), and the stored bitrate for the ring reservation.
SELECT id, name, CAST(coalesce(number, 0) AS INTEGER) AS number,
       CAST(enabled = 1 AND missing_since IS NULL AND deleted_at IS NULL AS INTEGER) AS visible,
       CAST(coalesce(bitrate_kbps, 0) AS INTEGER) AS bitrate_kbps
FROM live_channels WHERE id = ?;

-- name: ListLiveChannelStreamParams :many
-- The stored parameters of the entries of a channel (JSON of the probe) and their source names.
SELECT s.id, s.params, src.name AS source_name
FROM live_channel_streams s JOIN live_sources src ON src.id = s.source_id
WHERE s.channel_id = ? AND s.missing_since IS NULL;
