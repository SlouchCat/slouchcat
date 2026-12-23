-- Programme data of live TV, package 6 of concept 31 (package store/liveq, sections 13.1 to 13.4).
-- A programme source is a live_sources row of the kind guide: an own address, or derived from the
-- url-tvg of a list or the xmltv.php of a login (derived_from). Addresses are stored encrypted.
-- Times are Unix milliseconds. Keep these comments ASCII: sqlc counts bytes.

-- name: InsertLiveGuideSource :one
INSERT INTO live_sources (id, kind, name, address_enc, origin, derived_from, guide_timezone, user_agent, created_at, updated_at)
VALUES ((SELECT last + 1 FROM live_source_ids), 'guide', @name, @address_enc, @origin, @derived_from, @guide_timezone, @user_agent, @now, @now)
RETURNING id;

-- name: ListLiveDerivedGuides :many
-- The programme source that follows a list or a login (at most one).
SELECT id, address_enc FROM live_sources WHERE kind = 'guide' AND derived_from = @derived_from ORDER BY id;

-- name: SetLiveGuideAddress :exec
-- A new address of a derived programme source; the validators of the old one go.
UPDATE live_sources
SET address_enc = @address_enc, origin = @origin, fetch_etag = NULL, fetch_last_modified = NULL, updated_at = @now
WHERE id = @id AND kind = 'guide';

-- name: DeleteLiveGuideSource :exec
DELETE FROM live_sources WHERE id = @id AND kind = 'guide';

-- name: ListLiveGuideSources :many
-- Every programme source with what its load needs; the parent gives the kind (an Xtream login's
-- xmltv.php runs only on the button in sandbox mode) and, when the source sets none, the zone and
-- the User-Agent.
SELECT g.id, g.name, g.address_enc, g.derived_from, g.fetch_etag, g.fetch_last_modified, g.sync_at, g.sync_result,
       COALESCE(g.guide_timezone, p.guide_timezone) AS guide_timezone,
       COALESCE(g.user_agent, p.user_agent) AS user_agent,
       CAST(COALESCE(p.kind, '') AS TEXT) AS parent_kind
FROM live_sources AS g
LEFT JOIN live_sources AS p ON p.id = g.derived_from
WHERE g.kind = 'guide'
ORDER BY g.id;

-- name: SetLiveGuideFetch :exec
-- The result of a load with the validators of the answer (ETag, Last-Modified).
UPDATE live_sources
SET fetch_etag = @fetch_etag, fetch_last_modified = @fetch_last_modified, sync_at = @sync_at, sync_result = @sync_result
WHERE id = @id AND kind = 'guide';

-- name: UpsertLiveEpgChannel :exec
INSERT INTO live_epg_channels (source_id, epg_channel_id, names) VALUES (@source_id, @epg_channel_id, @names)
ON CONFLICT (source_id, epg_channel_id) DO UPDATE SET names = excluded.names;

-- name: DeleteLiveEpgChannelsExcept :exec
-- The channels of a source the new file no longer names (their programmes go with them).
DELETE FROM live_epg_channels
WHERE source_id = @source_id AND epg_channel_id NOT IN (SELECT value FROM json_each(@ids));

-- name: ListLiveEpgChannels :many
-- The channels of every programme source for the mapping; upcoming says a stored programme runs now
-- or within the next 24 hours.
SELECT e.source_id, e.epg_channel_id, e.names,
       CAST(EXISTS (SELECT 1 FROM live_programmes AS p WHERE p.source_id = e.source_id AND p.epg_channel_id = e.epg_channel_id
                    AND p.stop_ms > @now AND p.start_ms < @until) AS INTEGER) AS upcoming
FROM live_epg_channels AS e
ORDER BY e.source_id, e.epg_channel_id;

-- name: ListLiveEpgMappings :many
-- The channels with what the mapping needs (13.3), by number.
SELECT id, name, own_name, tvg_id, enabled, epg_source_id, epg_channel_id, epg_mode
FROM live_channels
WHERE missing_since IS NULL
ORDER BY number, id;

-- name: SetLiveChannelEpgMapping :exec
UPDATE live_channels SET epg_source_id = @epg_source_id, epg_channel_id = @epg_channel_id, epg_mode = @epg_mode WHERE id = @id;

-- name: SetLiveChannelEpgMappingIfUnchanged :exec
-- The automatic mapping of a load (13.3): only while the channel still has the mapping the load
-- read, so a mapping by hand set meanwhile stays.
UPDATE live_channels SET epg_source_id = @epg_source_id, epg_channel_id = @epg_channel_id, epg_mode = @epg_mode
WHERE id = @id AND epg_mode = @was_mode AND epg_source_id IS sqlc.narg('was_source_id')
  AND epg_channel_id IS sqlc.narg('was_channel_id');

-- name: DeleteLiveProgrammesOf :exec
DELETE FROM live_programmes WHERE source_id = @source_id AND epg_channel_id = @epg_channel_id;

-- name: DeleteLiveProgrammesExcept :exec
-- The programmes of a source's channels that no enabled channel follows any more.
DELETE FROM live_programmes
WHERE source_id = @source_id AND epg_channel_id NOT IN (SELECT value FROM json_each(@ids));

-- name: InsertLiveProgramme :exec
-- With the episode data of concept 32 section 7.7 (K32-T-33); categories is a JSON array or NULL.
INSERT INTO live_programmes (source_id, epg_channel_id, start_ms, stop_ms, title, subtitle, description,
                             season, episode, episode_id, series_id, categories, year)
VALUES (@source_id, @epg_channel_id, @start_ms, @stop_ms, @title, @subtitle, @description,
        @season, @episode, @episode_id, @series_id, @categories, @year)
ON CONFLICT (source_id, epg_channel_id, start_ms) DO UPDATE
SET stop_ms = excluded.stop_ms, title = excluded.title, subtitle = excluded.subtitle, description = excluded.description,
    season = excluded.season, episode = excluded.episode, episode_id = excluded.episode_id, series_id = excluded.series_id,
    categories = excluded.categories, year = excluded.year;

-- name: DeleteLiveProgrammesBefore :execrows
DELETE FROM live_programmes WHERE stop_ms <= @before;

-- name: ListLiveChannelProgrammes :many
-- The programmes of the mapped channels that overlap the window, by channel and start (the
-- now and next table in memory, the guide).
SELECT c.id AS channel_id, p.start_ms, p.stop_ms, p.title, p.subtitle, p.description
FROM live_channels AS c
JOIN live_programmes AS p ON p.source_id = c.epg_source_id AND p.epg_channel_id = c.epg_channel_id
WHERE c.epg_mode IN ('id', 'name', 'manual') AND p.stop_ms > @from AND p.start_ms < @until
ORDER BY c.id, p.start_ms;

-- name: ListLiveChannelLastStarts :many
-- The start of the latest programme of every mapped channel (dataUntil of the guide, read into the
-- table in memory): one search on the primary key of the programmes per channel, 0 without one. An
-- entry of @filler_ms or longer is no programme, as in ListLiveChannelSpans.
SELECT c.id AS channel_id,
       CAST(COALESCE((SELECT p.start_ms FROM live_programmes AS p
                      WHERE p.source_id = c.epg_source_id AND p.epg_channel_id = c.epg_channel_id
                        AND p.stop_ms - p.start_ms < CAST(@filler_ms AS INTEGER)
                      ORDER BY p.start_ms DESC LIMIT 1), 0) AS INTEGER) AS last_start_ms
FROM live_channels AS c
WHERE c.epg_mode IN ('id', 'name', 'manual') AND c.epg_source_id IS NOT NULL;

-- name: ListLiveChannelSpans :many
-- The stretches of every mapped channel with programmes (the gaps of the guide, read into the table
-- in memory): programmes less than an hour (@gap_ms) apart are one stretch, so a row per hole and
-- not per programme leaves the database. An entry of @filler_ms or longer (a "Sendepause" over days) is
-- no programme here: one such channel would hide the hole of all others. Disabled channels are read
-- too: one enabled later counts at once, and the guide takes only the channels the profile sees.
SELECT channel_id, CAST(MIN(start_ms) AS INTEGER) AS start_ms, CAST(MAX(stop_ms) AS INTEGER) AS stop_ms
FROM (SELECT channel_id, start_ms, stop_ms,
             SUM(CASE WHEN start_ms - before_ms < CAST(@gap_ms AS INTEGER) THEN 0 ELSE 1 END)
                 OVER (PARTITION BY channel_id ORDER BY start_ms) AS stretch
      FROM (SELECT c.id AS channel_id, p.start_ms, p.stop_ms,
                   LAG(p.stop_ms) OVER (PARTITION BY c.id ORDER BY p.start_ms) AS before_ms
            FROM live_channels AS c
            JOIN live_programmes AS p ON p.source_id = c.epg_source_id AND p.epg_channel_id = c.epg_channel_id
            WHERE c.epg_mode IN ('id', 'name', 'manual')
              AND p.stop_ms - p.start_ms < CAST(@filler_ms AS INTEGER)))
GROUP BY channel_id, stretch
ORDER BY channel_id, start_ms;

-- name: CountLiveEpgBySource :many
-- The channels and programmes each programme source holds (listLiveEpg).
SELECT g.id,
       CAST((SELECT COUNT(*) FROM live_epg_channels AS e WHERE e.source_id = g.id) AS INTEGER) AS channels,
       CAST((SELECT COUNT(*) FROM live_programmes AS p WHERE p.source_id = g.id) AS INTEGER) AS programmes
FROM live_sources AS g
WHERE g.kind = 'guide'
ORDER BY g.id;

-- name: GetLiveGuideSourceSync :one
SELECT id, name, derived_from, sync_at, sync_result FROM live_sources WHERE id = @id AND kind = 'guide';

-- name: ListLiveEpgChannelNames :many
-- The channels of the programme sources with their display names and the name of their source, for
-- the search of the administration (searchLiveEpgChannels); source_id 0 is every source.
SELECT e.source_id, g.name AS source_name, e.epg_channel_id, e.names
FROM live_epg_channels AS e
JOIN live_sources AS g ON g.id = e.source_id
WHERE (e.source_id = @source_id OR @source_id = 0)
ORDER BY e.source_id, e.epg_channel_id;

-- name: LiveEpgChannelExists :one
SELECT CAST(EXISTS (SELECT 1 FROM live_epg_channels WHERE source_id = @source_id AND epg_channel_id = @epg_channel_id) AS INTEGER);

-- name: GetLiveEpgNow :one
-- The programme of a programme channel at now, if any.
SELECT title, start_ms, stop_ms FROM live_programmes
WHERE source_id = @source_id AND epg_channel_id = @epg_channel_id AND start_ms <= @now AND stop_ms > @now
ORDER BY start_ms DESC LIMIT 1;

-- name: ListLiveChannelEpisodes :many
-- The programmes of one channel that overlap the window, with their episode data, through the
-- programme channel the channel is mapped to now (concept 32 sections 7.4 and 7.7, for the
-- recordings), by start, with the programme channel they were found in (a recording keeps it as the
-- fallback of section 7.4).
SELECT p.source_id, p.epg_channel_id, p.start_ms, p.stop_ms, p.title, p.subtitle, p.description,
       p.season, p.episode, p.episode_id, p.series_id, p.categories, p.year
FROM live_channels AS c
JOIN live_programmes AS p ON p.source_id = c.epg_source_id AND p.epg_channel_id = c.epg_channel_id
WHERE c.id = @channel_id AND c.epg_mode IN ('id', 'name', 'manual') AND p.stop_ms > @from AND p.start_ms < @until
ORDER BY p.start_ms;

-- name: GetLiveChannelEpgMapping :one
-- The programme channel a channel is mapped to now (concept 32 section 7.4); no row without a mapping.
SELECT epg_source_id, epg_channel_id FROM live_channels
WHERE id = @id AND epg_mode IN ('id', 'name', 'manual') AND epg_source_id IS NOT NULL AND epg_channel_id IS NOT NULL;

-- name: ListLiveEpgEpisodes :many
-- The programmes of one programme channel that overlap the window, with their episode data, by
-- start: the fallback of section 7.4 for a recording whose channel has no mapping any more.
SELECT p.source_id, p.epg_channel_id, p.start_ms, p.stop_ms, p.title, p.subtitle, p.description,
       p.season, p.episode, p.episode_id, p.series_id, p.categories, p.year
FROM live_programmes AS p
WHERE p.source_id = @source_id AND p.epg_channel_id = @epg_channel_id AND p.stop_ms > @from AND p.start_ms < @until
ORDER BY p.start_ms;
