-- Channel groups as a managed list, package 10 of concept 31 (plan k31-paket-10, D1, D3, D4, D8, D9).
-- A group has a name (unique without case), a position in the administrator's order (from 0) and the
-- source group it collects new channels from (source_title, NULL for a group made by hand). Channels
-- and groups are n:m. Times are Unix milliseconds. Keep these comments ASCII: sqlc counts bytes.

-- name: ListLiveGroups :many
-- Every group in the administrator's order with the count of its channels (listLiveGroups).
SELECT g.id, g.name, g.position, g.source_title,
       CAST((SELECT count(*) FROM live_channel_groups AS cg WHERE cg.group_id = g.id) AS INTEGER) AS channel_count
FROM live_groups AS g
ORDER BY g.position, g.id;

-- name: LiveGroupWithName :one
-- The group that has a name (without case), 0 when none has it.
SELECT CAST(coalesce((SELECT id FROM live_groups WHERE name = @name COLLATE NOCASE), 0) AS INTEGER) AS id;

-- name: LiveGroupBySourceTitle :one
-- The group that collects the new channels of a source group (D4), 0 when none does.
SELECT CAST(coalesce((SELECT id FROM live_groups WHERE source_title = @source_title COLLATE NOCASE), 0) AS INTEGER) AS id;

-- name: InsertLiveGroup :one
-- A new group behind the last one (createLiveGroup; a sync with source_title, D4).
INSERT INTO live_groups (name, position, source_title, created_at)
VALUES (@name, (SELECT coalesce(max(position), -1) + 1 FROM live_groups), @source_title, @now)
RETURNING id, name, position, source_title;

-- name: RenameLiveGroup :execrows
-- The source group stays (D4): new channels of it still land here.
UPDATE live_groups SET name = @name WHERE id = @id;

-- name: SetLiveGroupPosition :execrows
-- One row of a new order; the caller rewrites every position in one transaction (setLiveGroupOrder).
UPDATE live_groups SET position = @position WHERE id = @id;

-- name: DeleteLiveGroup :execrows
-- Its assignments go with it (ON DELETE CASCADE); the channels stay.
DELETE FROM live_groups WHERE id = @id;

-- name: ListLiveChannelGroups :many
-- Every assignment, for the in-memory catalog: by channel, then the groups in the administrator's order.
SELECT cg.channel_id, cg.group_id
FROM live_channel_groups AS cg
JOIN live_groups AS g ON g.id = cg.group_id
ORDER BY cg.channel_id, g.position, g.id;

-- name: ClearLiveChannelGroups :exec
-- First half of replacing the groups of one channel (updateLiveChannel groupIds); the caller adds the
-- new set with AddLiveChannelGroups in the same transaction.
DELETE FROM live_channel_groups WHERE channel_id = @channel_id;

-- name: AddLiveChannelGroups :exec
-- Puts one channel into groups; an unknown group is skipped, an existing assignment stays.
INSERT INTO live_channel_groups (channel_id, group_id)
SELECT @channel_id, g.id FROM live_groups AS g WHERE g.id IN (sqlc.slice('group_ids'))
ON CONFLICT DO NOTHING;

-- name: AddLiveChannelsToGroup :execrows
-- Puts channels into one group (updateLiveChannels addGroupId, a new channel of a sync); an unknown
-- channel is skipped, an existing assignment stays.
INSERT INTO live_channel_groups (channel_id, group_id)
SELECT c.id, @group_id FROM live_channels AS c WHERE c.id IN (sqlc.slice('channel_ids'))
ON CONFLICT DO NOTHING;

-- name: RemoveLiveChannelsFromGroup :execrows
-- Takes channels out of one group (updateLiveChannels removeGroupId).
DELETE FROM live_channel_groups
WHERE live_channel_groups.group_id = @group_id AND live_channel_groups.channel_id IN (sqlc.slice('channel_ids'));
