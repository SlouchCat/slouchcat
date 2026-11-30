-- The mapping of live TV channels to EPG channels (package store/liveq, concept 28 stage 2, 09 5,
-- 07-datenmodell.md 3.5; owner: package live/epg, mapping.go, and package live/catalog for the
-- list import, the merge, the tombstone and AdminLiveChannel.epg). One row per channel at most
-- (DR-19): auto (by an id), manual or none ("bewusst ohne"); no row is no mapping. Times are Unix
-- milliseconds. The EPG channels themselves are in epg.db (queries/epg/mapping.sql).

-- name: ListLiveEPGMapChannels :many
-- Every channel that is no tombstone with its mapping (LA-11 and the automatic mapping).
SELECT c.id, c.name, c.number, c.country, c.enabled, c.logo_state, c.logo_hash,
       e.mode, e.reason, e.source_id, e.xmltv_id, e.shift_minutes, e.shift_origin, e.orphaned_since
FROM live_channels c
LEFT JOIN live_channel_epg e ON e.channel_id = c.id
WHERE c.deleted_at IS NULL
ORDER BY c.number IS NULL, c.number, c.sort_key, c.id;

-- name: ListLiveEPGMapStreams :many
-- The ids of the entries of every channel that is no tombstone, in rank order (09 5.1 steps 1 and
-- 2): the Xtream id of an Xtream source is its tvg_id (epg_channel_id of get_live_streams).
SELECT s.channel_id, s.source_id, src.kind AS source_kind, s.tvg_id, s.tvg_shift_minutes
FROM live_channel_streams s
JOIN live_channels c ON c.id = s.channel_id
JOIN live_sources src ON src.id = s.source_id
WHERE c.deleted_at IS NULL
ORDER BY s.channel_id, s.rank, s.id;

-- name: GetLiveChannelEPG :one
-- The mapping of one channel with the name of its EPG source (AdminLiveChannel.epg).
SELECT e.channel_id, e.mode, e.reason, e.source_id, e.xmltv_id, e.shift_minutes, e.shift_origin, e.orphaned_since,
       CAST(COALESCE(s.name, '') AS TEXT) AS source_name
FROM live_channel_epg e
LEFT JOIN live_epg_sources s ON s.id = e.source_id
WHERE e.channel_id = @channel_id;

-- name: SetLiveChannelEPGAuto :execrows
-- The automatic mapping of a channel by an id: only a channel without a mapping or with an
-- automatic one, never a tombstone (09 5.1 step 0: a manual mapping and "bewusst ohne" stay). A
-- shift the administrator set stays.
INSERT INTO live_channel_epg (channel_id, mode, reason, source_id, xmltv_id, shift_minutes, shift_origin, orphaned_since, updated_at)
SELECT c.id, 'auto', @reason, @source_id, @xmltv_id, @shift_minutes, @shift_origin, NULL, @now
FROM live_channels c WHERE c.id = @channel_id AND c.deleted_at IS NULL
ON CONFLICT (channel_id) DO UPDATE
SET reason = excluded.reason, source_id = excluded.source_id, xmltv_id = excluded.xmltv_id,
    shift_minutes = CASE WHEN live_channel_epg.shift_origin = 'admin' THEN live_channel_epg.shift_minutes ELSE excluded.shift_minutes END,
    shift_origin = CASE WHEN live_channel_epg.shift_origin = 'admin' THEN 'admin' ELSE excluded.shift_origin END,
    orphaned_since = NULL, updated_at = excluded.updated_at
WHERE live_channel_epg.mode = 'auto';

-- name: SetLiveChannelEPGManual :execrows
-- A mapping by hand or "bewusst ohne" (09 5.3); never on a tombstone.
INSERT INTO live_channel_epg (channel_id, mode, reason, source_id, xmltv_id, shift_minutes, shift_origin, orphaned_since, updated_at)
SELECT c.id, @mode, sqlc.narg('reason'), sqlc.narg('source_id'), sqlc.narg('xmltv_id'), @shift_minutes, @shift_origin, NULL, @now
FROM live_channels c WHERE c.id = @channel_id AND c.deleted_at IS NULL
ON CONFLICT (channel_id) DO UPDATE
SET mode = excluded.mode, reason = excluded.reason, source_id = excluded.source_id, xmltv_id = excluded.xmltv_id,
    shift_minutes = excluded.shift_minutes, shift_origin = excluded.shift_origin, orphaned_since = NULL,
    updated_at = excluded.updated_at;

-- name: AcceptLiveChannelEPGSuggestion :execrows
-- A suggestion taken over (LA-11): a manual mapping of a channel that still has none.
INSERT INTO live_channel_epg (channel_id, mode, reason, source_id, xmltv_id, shift_minutes, shift_origin, orphaned_since, updated_at)
SELECT c.id, 'manual', 'suggestion', @source_id, @xmltv_id, @shift_minutes, @shift_origin, NULL, @now
FROM live_channels c WHERE c.id = @channel_id AND c.deleted_at IS NULL
ON CONFLICT (channel_id) DO NOTHING;

-- name: DeleteLiveChannelEPG :exec
-- The mapping goes: removed by hand, or the channel becomes a tombstone.
DELETE FROM live_channel_epg WHERE channel_id = @channel_id;

-- name: MarkLiveChannelEPGOrphaned :execrows
-- The EPG channel of the mapping was missing in the last import of its source (09 5.4).
UPDATE live_channel_epg SET orphaned_since = @now, updated_at = @now
WHERE channel_id = @channel_id AND mode IN ('auto', 'manual') AND orphaned_since IS NULL;

-- name: ClearLiveChannelEPGOrphaned :execrows
-- The EPG channel is back: the mapping holds again (09 5.4).
UPDATE live_channel_epg SET orphaned_since = NULL, updated_at = @now
WHERE channel_id = @channel_id AND orphaned_since IS NOT NULL;

-- name: CopyLiveChannelEPG :exec
-- take.epg of a merge: the channel that stays takes the mapping of another one (after
-- DeleteLiveChannelEPG of its own).
INSERT INTO live_channel_epg (channel_id, mode, reason, source_id, xmltv_id, shift_minutes, shift_origin, orphaned_since, updated_at)
SELECT @to_channel, e.mode, e.reason, e.source_id, e.xmltv_id, e.shift_minutes, e.shift_origin, e.orphaned_since, @now
FROM live_channel_epg e WHERE e.channel_id = @from_channel;

-- name: SyncLiveChannelEPGShift :execrows
-- tvg-shift of a list (stage 2 interpretation Z-11): the mapping of a channel with an entry of the
-- source follows the shift of its first entry that names one, unless the administrator set the
-- shift; without one it is 0 again. Only changed rows are written.
UPDATE live_channel_epg
SET shift_minutes = COALESCE((SELECT s.tvg_shift_minutes FROM live_channel_streams s
                              WHERE s.channel_id = live_channel_epg.channel_id AND s.tvg_shift_minutes IS NOT NULL
                              ORDER BY s.rank, s.id LIMIT 1), 0),
    shift_origin = CASE WHEN EXISTS (SELECT 1 FROM live_channel_streams s
                                     WHERE s.channel_id = live_channel_epg.channel_id AND s.tvg_shift_minutes IS NOT NULL)
                        THEN 'list' ELSE 'none' END,
    updated_at = @now
WHERE shift_origin <> 'admin'
  AND channel_id IN (SELECT s.channel_id FROM live_channel_streams s WHERE s.source_id = @source_id)
  AND (shift_minutes <> COALESCE((SELECT s.tvg_shift_minutes FROM live_channel_streams s
                                  WHERE s.channel_id = live_channel_epg.channel_id AND s.tvg_shift_minutes IS NOT NULL
                                  ORDER BY s.rank, s.id LIMIT 1), 0)
       OR shift_origin <> CASE WHEN EXISTS (SELECT 1 FROM live_channel_streams s
                                            WHERE s.channel_id = live_channel_epg.channel_id AND s.tvg_shift_minutes IS NOT NULL)
                               THEN 'list' ELSE 'none' END);

-- name: SetLiveSourceEPGOffer :exec
-- The site of the XMLTV address the list names (Z-6), written by every applied import.
UPDATE live_sources SET epg_offer_site = sqlc.narg('site') WHERE id = @id AND epg_offer_site IS NOT sqlc.narg('site');

-- name: CountLiveEPGSourcesAtSite :one
-- An offer is taken when a url EPG source has its site already (LiveSource.epgOffer).
SELECT COUNT(*) FROM live_epg_sources WHERE kind = 'url' AND site = @site;
