-- The mapping of channels to EPG channels in epg.db (package store/epgq, concept 28 stage 2, 09 5,
-- 07-datenmodell.md 3.7; owner: package live/epg, mapping.go): the EPG channels of every source,
-- the suggestions by name (rebuilt after every automatic mapping) and the preview of LA-11. The
-- mapping itself is in slouchcat.db (queries/live/epg_mapping.sql). Times are Unix milliseconds.

-- name: MapChannels :many
-- Every EPG channel of every source (the automatic mapping compares them in Go).
SELECT id, source_id, xmltv_id, display_names, last_seen_at FROM epg_channels ORDER BY source_id, id;

-- name: MapClearSuggestions :exec
DELETE FROM epg_suggestions;

-- name: MapInsertSuggestion :exec
INSERT INTO epg_suggestions (channel_id, epg_channel_id, rank, reason) VALUES (@channel_id, @epg_channel_id, @rank, @reason)
ON CONFLICT (channel_id, epg_channel_id) DO NOTHING;

-- name: MapSuggestedChannels :many
-- The channels with at least one suggestion and the best rank of each.
SELECT channel_id, CAST(MAX(rank) AS INTEGER) AS best FROM epg_suggestions GROUP BY channel_id;

-- name: MapSuggestionsOf :many
-- The suggestions of the channels, best first, with their EPG channel.
SELECT g.channel_id, g.rank, c.id AS epg_channel_id, c.source_id, c.xmltv_id, c.display_names
FROM epg_suggestions g
JOIN epg_channels c ON c.id = g.epg_channel_id
WHERE g.channel_id IN (sqlc.slice('channel_ids'))
ORDER BY g.channel_id, g.rank DESC, c.source_id, c.id;

-- name: MapPreview :many
-- The programme running at now and the next ones of one EPG channel (LA-11, "laeuft jetzt"); no
-- programme is longer than 24 hours (09 4).
SELECT p.start_utc, p.stop_utc, t.text AS title
FROM epg_programmes p
JOIN epg_titles t ON t.id = p.title_id
WHERE p.epg_channel_id = @epg_channel_id AND p.start_utc > CAST(@now_utc AS INTEGER) - 86400000
  AND (p.stop_utc IS NULL OR p.stop_utc > @now_utc)
ORDER BY p.start_utc, p.id
LIMIT @lim;

-- name: MapUntil :one
-- "Programmdaten bis ..." of one EPG channel; 0 without programmes.
SELECT CAST(COALESCE(MAX(COALESCE(stop_utc, start_utc)), 0) AS INTEGER) FROM epg_programmes WHERE epg_channel_id = @epg_channel_id;

-- name: MapSearchChannels :many
-- The EPG channels whose first name contains the folded needle (xmltv.NormTitle) or whose id or any
-- name (lower case) contains the needle, for the manual mapping (searchLiveEpgChannels).
SELECT id, source_id, xmltv_id, display_names
FROM epg_channels
WHERE instr(name_norm, CAST(@folded AS TEXT)) > 0 OR instr(lower(xmltv_id), CAST(@needle AS TEXT)) > 0
   OR instr(lower(display_names), CAST(@needle AS TEXT)) > 0
ORDER BY name_norm, source_id, id
LIMIT @lim;
