-- The channel list of a source next to the offer, package 14 of concept 31 (package store/liveq, plan
-- section 20.3.2, ADR 0061). live_source_entries holds every entry of a list or an Xtream login,
-- live_source_groups its groups; live_channels stays the offer. Addresses are stored encrypted; the
-- queries never decrypt. Times are Unix milliseconds. Keep these comments ASCII: sqlc counts bytes.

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
