-- Channel groups (package store/liveq, concept 28, 07-datenmodell.md 3.4, 7.2, 10.3, 10.4; 15 LA-08;
-- owner: package live/catalog). A group comes from a list (source_id and source_key: the
-- group-title or the Xtream category) or is an own one. Groups order the channels for the viewers;
-- they are no rights. A channel is in a group at most once (primary key). The import maintains the
-- memberships of origin 'source' in the groups of its source, never those of a channel with the
-- lock 'groups' and never an own group.

-- name: ListLiveGroups :many
SELECT g.id, g.name, g.source_id, g.source_key, g.name_locked, g.visible, g.position,
       CAST(COALESCE(src.name, '') AS TEXT) AS source_name,
       (SELECT count(*) FROM live_group_channels gc WHERE gc.group_id = g.id) AS channels
FROM live_groups g
LEFT JOIN live_sources src ON src.id = g.source_id
ORDER BY g.position, g.id;

-- name: GetLiveGroup :one
SELECT g.id, g.name, g.source_id, g.source_key, g.name_locked, g.visible, g.position,
       CAST(COALESCE(src.name, '') AS TEXT) AS source_name,
       (SELECT count(*) FROM live_group_channels gc WHERE gc.group_id = g.id) AS channels
FROM live_groups g
LEFT JOIN live_sources src ON src.id = g.source_id
WHERE g.id = @id;

-- name: InsertLiveGroup :one
-- A new group goes to the end of the order; an own group without source_id and source_key.
INSERT INTO live_groups (name, source_id, source_key, visible, position, created_at, updated_at)
VALUES (@name, sqlc.narg('source_id'), sqlc.narg('source_key'), @visible,
        (SELECT COALESCE(max(g.position) + 1, 0) FROM live_groups g), @now, @now)
RETURNING id;

-- name: UpdateLiveGroup :exec
UPDATE live_groups SET name = @name, name_locked = @name_locked, visible = @visible, updated_at = @now
WHERE id = @id;

-- name: DeleteLiveGroup :execrows
-- The memberships go with the cascade; a channel is never deleted.
DELETE FROM live_groups WHERE id = @id;

-- name: LiveGroupDelivered :one
-- Whether the source still delivers the group: an entry of the source names it.
SELECT EXISTS (SELECT 1 FROM live_channel_streams s
               WHERE s.source_id = @source_id AND s.group_in_source = @source_key) AS delivered;

-- name: ListLiveGroupIDs :many
SELECT id FROM live_groups ORDER BY position, id;

-- name: SetLiveGroupPosition :exec
UPDATE live_groups SET position = @position, updated_at = @now WHERE id = @id;

-- name: ListLiveGroupChannelIDs :many
SELECT channel_id FROM live_group_channels WHERE group_id = @group_id ORDER BY channel_id;

-- name: AddLiveGroupChannels :many
-- Adds channels by hand (bulk action add_group, editor of a group, a channel's groups); a channel
-- that is in the group already stays as it is. Returns the channels added.
INSERT INTO live_group_channels (group_id, channel_id, origin)
SELECT @group_id, c.id, 'manual' FROM live_channels c
WHERE c.id IN (sqlc.slice('channel_ids')) AND c.deleted_at IS NULL
ON CONFLICT (group_id, channel_id) DO NOTHING
RETURNING channel_id;

-- name: RemoveLiveGroupChannels :many
-- Returns the channels removed.
DELETE FROM live_group_channels
WHERE group_id = @group_id AND channel_id IN (sqlc.slice('channel_ids'))
RETURNING channel_id;

-- name: ListAllLiveGroupMemberships :many
-- Every membership with the groups of a channel in their order (the table of LA-05).
SELECT gc.channel_id, gc.group_id
FROM live_group_channels gc
JOIN live_groups g ON g.id = gc.group_id
ORDER BY gc.channel_id, g.position, g.id;

-- name: ListLiveChannelGroupIDs :many
SELECT gc.group_id
FROM live_group_channels gc
JOIN live_groups g ON g.id = gc.group_id
WHERE gc.channel_id = @channel_id
ORDER BY g.position, g.id;

-- name: DeleteLiveChannelGroups :exec
-- Every membership of a channel (a tombstone, 07 10.4).
DELETE FROM live_group_channels WHERE channel_id = ?;

-- name: ListLiveChannelIDsAlive :many
-- The channels a group or a bulk action may name: every channel that is not a tombstone.
SELECT id FROM live_channels WHERE deleted_at IS NULL ORDER BY id;

-- name: DetachLiveSourceGroups :exec
-- Before a source is deleted its groups become own groups in the same transaction (07 3.4, 10.3);
-- the foreign key without an action refuses a delete that forgot this step.
UPDATE live_groups SET source_id = NULL, source_key = NULL, updated_at = @now WHERE source_id = @source_id;

-- name: ListLiveSourceNewGroupKeys :many
-- The group names of the entries of a source that have no group yet, in the order of their name.
SELECT DISTINCT CAST(s.group_in_source AS TEXT) AS source_key
FROM live_channel_streams s
WHERE s.source_id = @source_id AND s.group_in_source IS NOT NULL AND trim(s.group_in_source) <> ''
  AND NOT EXISTS (SELECT 1 FROM live_groups g WHERE g.source_id = s.source_id AND g.source_key = s.group_in_source)
ORDER BY 1 COLLATE NOCASE, 1;

-- name: DeleteStaleLiveSourceMemberships :exec
-- The import: a channel leaves a group of its source that none of its entries of the source names
-- any more. Memberships by hand, own groups and channels with the lock 'groups' stay; the lock is
-- read here, never from the comparison (RD-03).
DELETE FROM live_group_channels AS gc
WHERE gc.origin = 'source'
  AND gc.group_id IN (SELECT g.id FROM live_groups g WHERE g.source_id = @source_id)
  AND NOT EXISTS (SELECT 1 FROM live_channel_locks l WHERE l.channel_id = gc.channel_id AND l.field = 'groups')
  AND NOT EXISTS (SELECT 1 FROM live_channel_streams s
                  JOIN live_groups g ON g.id = gc.group_id
                  WHERE s.channel_id = gc.channel_id AND s.source_id = @source_id AND s.group_in_source = g.source_key);

-- name: InsertLiveSourceMemberships :exec
-- The import: every channel of the source joins the groups its entries name (once per group),
-- except a channel with the lock 'groups'.
INSERT INTO live_group_channels (group_id, channel_id, origin)
SELECT DISTINCT g.id, s.channel_id, 'source'
FROM live_channel_streams s
JOIN live_groups g ON g.source_id = s.source_id AND g.source_key = s.group_in_source
JOIN live_channels c ON c.id = s.channel_id AND c.deleted_at IS NULL
WHERE s.source_id = @source_id
  AND NOT EXISTS (SELECT 1 FROM live_channel_locks l WHERE l.channel_id = s.channel_id AND l.field = 'groups')
ON CONFLICT (group_id, channel_id) DO NOTHING;
