-- The programme data in the overview of the live TV administration (package store/liveq, concept
-- 28 stage 2, LA-01; owner: package live, overview.go).

-- name: CountLiveChannelsWithoutEPG :one
-- Enabled channels that are no tombstone without programme data: no mapping, or a mapping whose
-- EPG channel is gone (orphaned). A channel marked "bewusst ohne" (mode none) is no warning.
SELECT count(*)
FROM live_channels c
LEFT JOIN live_channel_epg e ON e.channel_id = c.id
WHERE c.deleted_at IS NULL AND c.enabled = 1
  AND (e.channel_id IS NULL OR (e.mode <> 'none' AND e.orphaned_since IS NOT NULL));
