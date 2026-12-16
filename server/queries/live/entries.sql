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
-- One group of a source not chosen; a title the source does not list yet gets its row, so no sync
-- brings its entries into the offer (disabledGroups of a source until package 14.4).
INSERT INTO live_source_groups (source_id, title, prefix, chosen, created_at)
VALUES (@source_id, @title, @prefix, 0, @now)
ON CONFLICT (source_id, title) DO UPDATE SET chosen = 0;

-- name: SetLiveSourceGroupTarget :exec
-- The viewers' group new channels of a group of a source go to, and the name it is made again with.
UPDATE live_source_groups SET group_id = @group_id, group_name = @group_name WHERE id = @id;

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
