-- Around the channel lists of concept 34, sections 4.1 and 4.3 to 4.5 (package store/liveq,
-- internal/live/lists_support.go): logos before the choice, mapping before saving, the interface of
-- the grants, the switch of the quality. Keep these comments ASCII: sqlc counts bytes.

-- name: GetLiveEntryLogoSource :one
-- What fetching the logo of an entry needs: its address, and what keeps the credentials of the source
-- away from it (as ListLiveLogosDue).
SELECT e.id, e.logo_url_enc, s.kind AS source_kind, s.address_enc, s.xtream_user_enc, s.xtream_pass_enc,
       COALESCE(e.http_user_agent, s.user_agent) AS user_agent
FROM live_source_entries AS e
JOIN live_sources AS s ON s.id = e.source_id
WHERE e.id = @id;

-- name: SetLiveGrantInterface :exec
-- setLiveGrantInterface: one granted multicast group joins on another interface.
UPDATE live_grants SET interface = @interface WHERE id = @id AND kind = 'multicast';

-- name: GetLiveQualityEntry :one
-- An entry with every value a channel takes over from its source and the channel that has the entry
-- in television (0: none), for the switch of the quality.
SELECT e.id, e.source_id, e.source_key, e.source_group_id, e.name, e.tvg_id, e.tvg_name, e.logo_url_enc,
       e.http_user_agent, e.http_referrer, e.stream_url_enc, e.drm, e.missing_since, sg.title AS group_title,
       CAST(coalesce(c.id, 0) AS INTEGER) AS channel_id,
       CAST(coalesce(c.own_name, c.name, '') AS TEXT) AS channel_name
FROM live_source_entries AS e
JOIN live_source_groups AS sg ON sg.id = e.source_group_id
LEFT JOIN live_channels AS c ON c.entry_id = e.id
WHERE e.id = @id;

-- name: SwitchLiveChannelEntry :exec
-- The channel stands for another entry of its source from now on: every value of the source is that of
-- the new entry, what the stream of the old one taught (formats, unplayable) is gone, and an automatic
-- mapping becomes one by hand, so the next load keeps it. Its own values stay.
UPDATE live_channels
SET entry_id = @entry_id, source_key = @source_key, name = @name, tvg_id = @tvg_id, tvg_name = @tvg_name,
    group_title = @group_title, logo_url_enc = @logo_url_enc, http_user_agent = @http_user_agent,
    http_referrer = @http_referrer, stream_url_enc = @stream_url_enc, unplayable = @unplayable,
    missing_since = NULL, formats = NULL,
    logo_state = CASE WHEN CAST(@logo_changed AS INTEGER) = 1 THEN 'none' ELSE logo_state END,
    epg_mode = CASE WHEN epg_mode IN ('id', 'name') AND epg_source_id IS NOT NULL THEN 'manual' ELSE epg_mode END
WHERE id = @id;

-- name: SetLiveEntryFormerChannel :exec
-- The entry a channel had before the switch of its quality keeps the channel, for a browser that still
-- names the entry.
UPDATE live_source_entries SET former_channel_id = @channel_id WHERE id = @id;

-- name: ListLiveQualitySiblings :many
-- The entries of the source group of an entry, for the qualities of its tile (tileKeyOf decides which
-- belong together), with the channel in television that has each (0: none).
SELECT e.id, e.name, e.quality, e.source_group_id, CAST(e.missing_since IS NOT NULL AS INTEGER) AS missing,
       CAST(coalesce(c.id, 0) AS INTEGER) AS channel_id
FROM live_source_entries AS e
LEFT JOIN live_channels AS c ON c.entry_id = e.id
WHERE e.source_group_id = (SELECT x.source_group_id FROM live_source_entries AS x WHERE x.id = @id)
ORDER BY e.id;

-- name: SwitchOffLiveSingleChannel :exec
-- A single address made in the guided steps: its one channel is off until a channel list has it.
UPDATE live_channels SET enabled = 0 WHERE source_id = @source_id AND entry_id IS NULL;

-- name: ListLiveMatchChannels :many
-- Every channel in television with what the mapping needs (as ListLiveEpgMappings, the missing ones
-- too), and the entry it stands for (0: a single address).
SELECT id, CAST(coalesce(entry_id, 0) AS INTEGER) AS entry_id, name, own_name, tvg_id, epg_source_id, epg_channel_id, epg_mode,
       CAST(missing_since IS NOT NULL AS INTEGER) AS missing
FROM live_channels
ORDER BY number, id;

-- name: ListLiveMatchEntries :many
-- Entries that are not in television with what the mapping needs: the own name and the mapping by hand
-- they kept when they left it come back with them.
SELECT e.id, e.name, e.tvg_id, e.kept_own_name, e.kept_epg_source_id, e.kept_epg_channel_id
FROM live_source_entries AS e
WHERE e.id IN (sqlc.slice('ids')) AND NOT EXISTS (SELECT 1 FROM live_channels AS c WHERE c.entry_id = e.id);

-- name: ListLiveDrafts :many
-- The drafts of the sources that are not saved yet.
SELECT id, CAST(setup AS TEXT) AS setup FROM live_sources WHERE setup IS NOT NULL ORDER BY id;

-- name: ListLiveDraftEntries :many
-- Entries a draft would bring into television: listed by their source and no channel yet.
SELECT e.id, e.source_id, e.stream_url_enc
FROM live_source_entries AS e
WHERE e.id IN (sqlc.slice('ids')) AND e.missing_since IS NULL
  AND NOT EXISTS (SELECT 1 FROM live_channels AS c WHERE c.entry_id = e.id);
