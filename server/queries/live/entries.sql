-- The channel list of a source next to the offer, package 14 of concept 31 (package store/liveq, plan
-- section 20.3.2, ADR 0061). live_source_entries holds every entry of a list or an Xtream login,
-- live_source_groups its groups; live_channels stays the offer. Addresses are stored encrypted; the
-- queries never decrypt. Times are Unix milliseconds. Keep these comments ASCII: sqlc counts bytes.

-- name: ListLiveSourceGroups :many
-- The groups of one source for a sync, by their title.
SELECT id, title, chosen, group_id, group_name
FROM live_source_groups
WHERE source_id = @source_id
ORDER BY id;

-- name: UpsertLiveSourceGroup :one
-- A group of a source, made when it is missing; an existing row keeps its choice and its target.
INSERT INTO live_source_groups (source_id, title, prefix, chosen, created_at)
VALUES (@source_id, @title, @prefix, @chosen, @now)
ON CONFLICT (source_id, title) DO UPDATE SET prefix = excluded.prefix
RETURNING id, title, chosen, group_id, group_name;

-- name: ChooseLiveSourceGroups :exec
-- Every group of a source chosen (the first half of storing the groups not chosen).
UPDATE live_source_groups SET chosen = 1 WHERE source_id = @source_id;

-- name: UnchooseLiveSourceGroup :exec
-- One group of a source not chosen; a title the source does not list yet gets its row, so a later
-- sync brings its entries in off (until package 14.2: disabledGroups of a source).
INSERT INTO live_source_groups (source_id, title, prefix, chosen, created_at)
VALUES (@source_id, @title, @prefix, 0, @now)
ON CONFLICT (source_id, title) DO UPDATE SET chosen = 0;

-- name: SetLiveSourceGroupTarget :exec
-- The viewers' group new channels of a group of a source go to, and the name it is made again with.
UPDATE live_source_groups SET group_id = @group_id, group_name = @group_name WHERE id = @id;

-- name: UpsertLiveSourceEntry :one
-- An entry of the list with the values of the source and what is derived from its name; an existing
-- entry takes the new values and is no longer missing. The own values (kept_*, is_new) stay.
INSERT INTO live_source_entries (source_id, source_key, source_group_id, name, tvg_id, tvg_name, list_number,
                                 logo_url_enc, http_user_agent, http_referrer, stream_url_enc, drm,
                                 prefix, quality, backup, derived, created_at)
VALUES (@source_id, @source_key, @source_group_id, @name, @tvg_id, @tvg_name, @list_number,
        @logo_url_enc, @http_user_agent, @http_referrer, @stream_url_enc, @drm,
        @prefix, @quality, @backup, @derived, @now)
ON CONFLICT (source_id, source_key) DO UPDATE
SET source_group_id = excluded.source_group_id, name = excluded.name, tvg_id = excluded.tvg_id,
    tvg_name = excluded.tvg_name, list_number = excluded.list_number, logo_url_enc = excluded.logo_url_enc,
    http_user_agent = excluded.http_user_agent, http_referrer = excluded.http_referrer,
    stream_url_enc = excluded.stream_url_enc, drm = excluded.drm, prefix = excluded.prefix,
    quality = excluded.quality, backup = excluded.backup, derived = excluded.derived, missing_since = NULL
RETURNING id;

-- name: MarkLiveSourceEntriesMissing :exec
UPDATE live_source_entries
SET missing_since = @now
WHERE live_source_entries.missing_since IS NULL AND live_source_entries.id IN (sqlc.slice('ids'));

-- name: DeleteLiveSourceEntriesMissingBefore :execrows
-- Entries missing in their source for 14 days are removed (9.3); the channel of one goes with it
-- (live_channels.entry_id ON DELETE CASCADE).
DELETE FROM live_source_entries WHERE missing_since IS NOT NULL AND missing_since < @before;

-- name: ListLiveSourceEntriesToDerive :many
-- A portion of the entries whose derived values are older than the rules of the code (derive.go).
SELECT id, name
FROM live_source_entries
WHERE derived < @version
ORDER BY id
LIMIT @limit;

-- name: SetLiveSourceEntryDerived :exec
UPDATE live_source_entries
SET prefix = @prefix, quality = @quality, backup = @backup, derived = @derived
WHERE id = @id;
