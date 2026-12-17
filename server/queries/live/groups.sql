-- Channel groups as a managed list, package 10 of concept 31 (plan k31-paket-10, D1, D3, D4, D8, D9).
-- A group has a name (unique without case), a position in the administrator's order (from 0) and the
-- source it came from (origin_source_id, NULL for a group made by hand; package 14.1). Which group new
-- channels of a group of a source go to stands on live_source_groups (entries.sql). Channels and
-- groups are n:m. Times are Unix milliseconds. Keep these comments ASCII: sqlc counts bytes.
-- Package 12 (plan k31-paket-12, D1 and D2): hidden hides a group from the viewers; position is the
-- place of a channel in a group (only rising, gaps allowed, a tie by number, then id). A channel new
-- to a group comes at its end.

-- name: ListLiveGroups :many
-- Every group in the administrator's order with the count of its channels (listLiveGroups) and of
-- the chosen groups of sources that target it, which make it again when it is deleted (9.3).
SELECT g.id, g.name, g.position, g.origin_source_id, g.hidden,
       CAST((SELECT count(*) FROM live_channel_groups AS cg WHERE cg.group_id = g.id) AS INTEGER) AS channel_count,
       CAST((SELECT count(*) FROM live_source_groups AS sg WHERE sg.group_id = g.id AND sg.chosen = 1) AS INTEGER) AS recreated_by
FROM live_groups AS g
ORDER BY g.position, g.id;

-- name: LiveGroupWithName :one
-- The group that has a name (without case), 0 when none has it.
SELECT CAST(coalesce((SELECT id FROM live_groups WHERE name = @name COLLATE NOCASE), 0) AS INTEGER) AS id;

-- name: InsertLiveGroup :one
-- A new group behind the last one (createLiveGroup; a sync with the source it came from, D4).
INSERT INTO live_groups (name, position, origin_source_id, created_at)
VALUES (@name, (SELECT coalesce(max(position), -1) + 1 FROM live_groups), @origin_source_id, @now)
RETURNING id, name, position, origin_source_id;

-- name: RenameLiveGroup :execrows
-- The groups of the sources stay (D4): new channels of them still land here.
UPDATE live_groups SET name = @name WHERE id = @id;

-- name: RenameLiveSourceGroupTargets :exec
-- The groups of the sources that target a renamed group make it again with its new name.
UPDATE live_source_groups SET group_name = @name WHERE group_id = @id;

-- name: SetLiveGroupHidden :execrows
-- Hides a group from the viewers or shows it again (updateLiveGroup hidden, D3).
UPDATE live_groups SET hidden = @hidden WHERE id = @id;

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

-- name: ListLiveGroupMembers :many
-- The channels of every group (group_id 0) or of one, by group in the administrator's order, then by
-- the order of the group (D6).
SELECT cg.group_id, cg.channel_id, cg.position
FROM live_channel_groups AS cg
JOIN live_groups AS g ON g.id = cg.group_id
JOIN live_channels AS c ON c.id = cg.channel_id
WHERE (cg.group_id = @group_id OR @group_id = 0)
ORDER BY g.position, g.id, cg.position, c.number IS NULL, c.number, c.id;

-- name: ClearLiveChannelGroups :exec
-- First half of replacing the groups of one channel (updateLiveChannel groupIds); the caller adds the
-- new set with AddLiveChannelGroups in the same transaction.
DELETE FROM live_channel_groups WHERE channel_id = @channel_id;

-- name: KeepLiveChannelGroups :exec
-- Takes one channel out of every group but those named (updateLiveChannel groupIds); the groups it
-- stays in keep its place. An empty set is ClearLiveChannelGroups.
DELETE FROM live_channel_groups
WHERE live_channel_groups.channel_id = @channel_id AND live_channel_groups.group_id NOT IN (sqlc.slice('group_ids'));

-- name: AddLiveChannelGroups :exec
-- Puts one channel into groups, at the end of each (D2); an unknown group is skipped, an existing
-- assignment keeps its place.
INSERT INTO live_channel_groups (channel_id, group_id, position)
SELECT @channel_id, g.id,
       (SELECT coalesce(max(m.position), -1) + 1 FROM live_channel_groups AS m WHERE m.group_id = g.id)
FROM live_groups AS g WHERE g.id IN (sqlc.slice('group_ids'))
ON CONFLICT DO NOTHING;

-- name: AddLiveChannelsToGroup :execrows
-- Puts channels into one group at its end, by number, then id (updateLiveChannels addGroupId, a new
-- channel of a sync, D2); an unknown channel is skipped, an existing assignment keeps its place.
INSERT INTO live_channel_groups (channel_id, group_id, position)
SELECT c.id, @group_id,
       (SELECT coalesce(max(m.position), -1) FROM live_channel_groups AS m WHERE m.group_id = @group_id)
         + row_number() OVER (ORDER BY c.number IS NULL, c.number, c.id)
FROM live_channels AS c WHERE c.id IN (sqlc.slice('channel_ids'))
ON CONFLICT DO NOTHING;

-- name: LiveGroupEndPosition :one
-- The position behind the last channel of a group (0 when empty).
SELECT CAST(coalesce((SELECT max(position) + 1 FROM live_channel_groups WHERE group_id = @group_id), 0) AS INTEGER) AS position;

-- name: ShiftLiveGroupPositions :exec
-- Makes room in a group: every channel from position on moves back by count (placeLiveGroupChannels).
UPDATE live_channel_groups SET position = position + @count
WHERE group_id = @group_id AND position >= @position;

-- name: PlaceLiveChannelInGroup :execrows
-- Puts one channel at a position of a group, or moves it there; an unknown channel is skipped.
INSERT INTO live_channel_groups (channel_id, group_id, position)
SELECT c.id, @group_id, @position FROM live_channels AS c WHERE c.id = @channel_id
ON CONFLICT (channel_id, group_id) DO UPDATE SET position = excluded.position;

-- name: RemoveLiveChannelsFromGroup :execrows
-- Takes channels out of one group (updateLiveChannels removeGroupId).
DELETE FROM live_channel_groups
WHERE live_channel_groups.group_id = @group_id AND live_channel_groups.channel_id IN (sqlc.slice('channel_ids'));

-- name: ListLiveChannelsSwitchedOn :many
-- The channels switched on and listed by their source (deleteLiveGroups counts those of them that
-- deleting hidden groups makes visible).
SELECT id FROM live_channels WHERE enabled = 1 AND missing_since IS NULL;
