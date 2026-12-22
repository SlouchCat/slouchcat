-- Channel lists in guided steps, concept 34 sections 4.2, 5.1 and 5.2 (package store/liveq,
-- internal/live/lists_edit.go): the draft of a source that is not saved yet, the marks "neu" and
-- saving the lists. Keep these comments ASCII: sqlc counts bytes.

-- name: GetLiveSourceSetup :one
-- The draft of a source (NULL: its channel lists were saved, or it never had one).
SELECT setup, setup_revision FROM live_sources WHERE id = @id;

-- name: SetLiveSourceSetup :one
-- Stores the draft, or ends it with NULL; the answer is its new revision.
UPDATE live_sources SET setup = @setup, setup_revision = setup_revision + 1, updated_at = @now WHERE id = @id
RETURNING setup_revision;

-- name: ClearLiveSourceNew :execrows
-- "Nicht mehr zeigen" for every entry of one source.
UPDATE live_source_entries SET is_new = 0 WHERE source_id = @source_id AND is_new = 1;

-- name: ListLiveRefEntries :many
-- Entries by id with what putting them into a channel list needs: their channel (0: not in
-- television), the one that had the entry before its quality was switched (0: none), whether the
-- source still lists them and whether the source has a draft.
SELECT e.id, e.source_id, CAST(e.missing_since IS NOT NULL AS INTEGER) AS missing,
       CAST(coalesce(c.id, 0) AS INTEGER) AS channel_id, CAST(coalesce(e.former_channel_id, 0) AS INTEGER) AS former_channel_id, CAST(s.setup IS NOT NULL AS INTEGER) AS has_setup
FROM live_source_entries AS e
JOIN live_sources AS s ON s.id = e.source_id
LEFT JOIN live_channels AS c ON c.entry_id = e.id
WHERE e.id IN (sqlc.slice('ids'));

-- name: ListLiveRefSingles :many
-- The channels of single addresses among the ids (a channel of a list is named by its entry).
SELECT c.id, c.source_id, c.enabled, CAST(s.setup IS NOT NULL AS INTEGER) AS has_setup
FROM live_channels AS c
JOIN live_sources AS s ON s.id = c.source_id
WHERE c.entry_id IS NULL AND c.id IN (sqlc.slice('ids'));

-- name: ListLiveDraftSingles :many
-- The channels of single addresses whose source has a draft: only saving it switches them on.
SELECT c.id FROM live_channels AS c JOIN live_sources AS s ON s.id = c.source_id WHERE s.setup IS NOT NULL;

-- name: ListLiveListMemberRows :many
-- The channels of channel lists as the administration shows them there (LiveListMember).
SELECT c.id, c.entry_id, c.source_id, c.stream_url_enc, s.name AS source_name, c.name, c.own_name, c.number, c.epg_mode, c.enabled,
       CAST(coalesce(e.quality, '') AS TEXT) AS quality,
       CAST(c.missing_since IS NOT NULL AS INTEGER) AS missing,
       CAST(c.logo_state = 'ok' AND c.logo_hash IS NOT NULL AS INTEGER) AS has_logo
FROM live_channels AS c
JOIN live_sources AS s ON s.id = c.source_id
LEFT JOIN live_source_entries AS e ON e.id = c.entry_id
WHERE c.id IN (sqlc.slice('ids'));

-- name: CountLiveChannelsWithoutList :one
-- The channels switched on that are in no channel list ("Ohne Liste").
SELECT count(*) FROM live_channels AS c
WHERE c.enabled = 1 AND NOT EXISTS (SELECT 1 FROM live_channel_groups AS cg WHERE cg.channel_id = c.id);

-- name: ListLiveListsOfChannels :many
-- The channel lists of channels, those of one channel in the order of the administration.
SELECT cg.channel_id, cg.group_id
FROM live_channel_groups AS cg
JOIN live_groups AS g ON g.id = cg.group_id
WHERE cg.channel_id IN (sqlc.slice('ids'))
ORDER BY cg.channel_id, g.position, g.id;

-- name: CountLiveChannelsRecordings :one
-- Section 3 point 5: the planned and running recordings of channels, of all accounts.
SELECT count(*) FROM recordings
WHERE state IN ('planned', 'waiting', 'recording') AND deleting = 0 AND channel_id IN (sqlc.slice('ids'));

-- name: CountLiveChannelsRecordingRules :one
-- Section 3 point 5: the series rules on channels, of all accounts.
SELECT count(*) FROM recording_rules WHERE channel_id IN (sqlc.slice('ids'));

-- name: ListLiveChannelsOff :many
-- The channels among the ids that are switched off and can be on: one with DRM never plays here.
SELECT id, source_id FROM live_channels
WHERE enabled = 0 AND (unplayable IS NULL OR unplayable <> 'drm') AND id IN (sqlc.slice('ids'))
ORDER BY id;
