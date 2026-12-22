-- Live TV, package 1 of concept 31 (package store/liveq, sections 5.9 and 14). Only package live
-- imports it (depguard rule "liveq"); it never touches items, media_files or tracks (CLAUDE.md
-- rule 2). Addresses are stored encrypted (address_enc, stream_url_enc); the queries never decrypt.
-- Times are Unix milliseconds.

-- name: InsertLiveSource :one
-- The id of a deleted source never comes back (live_source_ids, migration 00118), here and in every
-- other insert of a source.
INSERT INTO live_sources (id, kind, name, address_enc, origin, created_at, updated_at)
VALUES ((SELECT last + 1 FROM live_source_ids), 'stream', @name, @address_enc, @origin, @now, @now)
RETURNING *;

-- name: InsertLiveChannel :one
-- The one channel of a single address (source_key 'stream'), enabled, named like its source, with
-- the next free number behind the last channel (migration 00102, section 9.3).
INSERT INTO live_channels (source_id, source_key, name, number, stream_url_enc, enabled, created_at)
VALUES (@source_id, 'stream', @name, (SELECT coalesce(max(number), 0) + 1 FROM live_channels), @stream_url_enc, 1, @now)
RETURNING *;

-- name: GetLiveSource :one
SELECT * FROM live_sources WHERE id = @id;

-- name: UpdateLiveSource :execrows
-- The caller reads the source first and writes every field (an absent field keeps its old value).
UPDATE live_sources SET name = @name, address_enc = @address_enc, origin = @origin, updated_at = @now
WHERE id = @id;

-- name: UpdateLiveSourceChannel :execrows
-- The one channel of a single address follows the name and the address of its source.
UPDATE live_channels SET name = @name, stream_url_enc = @stream_url_enc
WHERE source_id = @source_id AND source_key = 'stream';

-- name: DeleteLiveSource :execrows
-- Its channel goes with it (ON DELETE CASCADE).
DELETE FROM live_sources WHERE id = @id;

-- name: ListLiveSources :many
-- Every source with the id of its one channel, ordered by name, then id (listLiveSources).
SELECT s.id, s.kind, s.name, s.origin, s.created_at, c.id AS channel_id
FROM live_sources AS s
JOIN live_channels AS c ON c.source_id = s.id AND c.source_key = 'stream'
ORDER BY s.name, s.id;

-- name: ListLiveCatalog :many
-- Every channel with its source: the in-memory catalog of package live, read at start and after every
-- change of the administration, never on the data path. Ordered by channel number, then id (since
-- contract 1.59.0; a channel of package 1 always has a number, migration 00102). Since package 3 with
-- what the slots of a login (5.6), keeping warm (7.2) and the viewers' list (9.3) need.
SELECT c.id, c.source_id, c.name, c.own_name, c.number, c.group_title, c.enabled, c.keep_warm,
       c.unplayable, c.missing_since, c.stream_url_enc, c.http_user_agent, c.http_referrer, c.formats,
       c.logo_state, c.logo_hash, s.kind AS source_kind, s.origin, s.only_home
FROM live_channels AS c
JOIN live_sources AS s ON s.id = c.source_id
ORDER BY c.number IS NULL, c.number, c.id;

-- name: ListLiveSourceLogins :many
-- Every source with what decides its login and its reception slots (5.6): the address (or the
-- server of a login), the user of a login, the slots it sets, "shares slots with", the lock time and
-- the max_connections of an Xtream login.
SELECT id, kind, address_enc, xtream_user_enc, slots, shares_slots_with, lock_ms, xtream_max_conn, user_agent
FROM live_sources
ORDER BY id;

-- name: SetLiveLoginLock :exec
-- The lock time a login learned (5.6), stored in each of its sources.
UPDATE live_sources
SET lock_ms = @lock_ms
WHERE live_sources.id IN (sqlc.slice('ids'));

-- name: LiveViewerRights :many
-- The recheck of running streams (every 60 s, one query for all): per login session of ids that is
-- still valid (not revoked, not expired) its active profile and the right of the account and of that
-- profile. A session missing from the answer is no longer valid.
SELECT s.id AS session_id, s.profile_id, a.live_tv AS account_live_tv,
       CAST(COALESCE(p.live_tv, 0) AS INTEGER) AS profile_live_tv
FROM sessions AS s
JOIN accounts AS a ON a.id = s.account_id
LEFT JOIN profiles AS p ON p.id = s.profile_id
WHERE s.id IN (sqlc.slice('session_ids')) AND s.revoked_at IS NULL AND s.expires_at > @now;

-- name: AddLiveWatchTime :exec
-- Adds watched time to one quarter hour of a profile; a quarter never holds more than 15 minutes.
INSERT INTO live_watch_time (profile_id, quarter, played_ms)
VALUES (@profile_id, @quarter, min(900000, @played_ms))
ON CONFLICT (profile_id, quarter) DO UPDATE SET
    played_ms = min(900000, live_watch_time.played_ms + excluded.played_ms);

-- name: DeleteOldLiveWatchTime :execrows
-- Watch time older than the K-5 report needs (quarter < @before_quarter).
DELETE FROM live_watch_time WHERE quarter < @before_quarter;

-- name: ListLiveViewerDevices :many
-- The name of the device of each login session of ids, for the viewers of the overview (11.6),
-- like the stream overview names the device of a playback (devices.name: the name an app or TV
-- gave at its login, the name a browser reported). Only the name: the device id is a secret. A
-- session without a named device is absent.
SELECT s.id AS session_id, d.name AS device_name
FROM sessions AS s
JOIN devices AS d ON d.id = s.device_id
WHERE s.id IN (sqlc.slice('session_ids')) AND d.name IS NOT NULL AND d.name <> '';
