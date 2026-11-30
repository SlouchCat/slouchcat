-- The programme guide of the viewers in epg.db (package store/epgq, concept 28 stage 2, 09 8;
-- owner: package live/epg, guide.go, programme.go, home.go, images.go). The channels, their
-- visibility and their mapping come from slouchcat.db; Go joins both files and passes the EPG
-- channels of the visible channels here as ids. No programme is longer than 24 hours (09 4), so
-- a lower bound of the window minus 86400000 ms keeps every query on the index
-- (epg_channel_id, start_utc). Every sqlc.slice comes after the other parameters, and a limit
-- appears once before it too: sqlc numbers the parameters, which holds only ahead of a slice.
-- Times are Unix milliseconds in the time of the source (without the
-- shift of a mapping, which package live/epg adds).

-- name: GuideChannelKeys :many
-- The EPG channels of the sources: the small map from (source, xmltv id) to the row (09 8.1).
SELECT id, source_id, xmltv_id
FROM epg_channels
WHERE source_id IN (sqlc.slice('source_ids'));

-- name: GuideProgrammes :many
-- The programmes of the channels in the window [from, to): a programme that starts before from
-- and ends after it is included; an unknown end counts as open (09 4).
SELECT p.id, p.epg_channel_id, p.start_utc, p.stop_utc, p.flags, p.title_id, p.title_norm, p.categories, p.is_new,
       p.icon_url, t.text AS title, s.text AS subtitle
FROM epg_programmes p
JOIN epg_titles t ON t.id = p.title_id
LEFT JOIN epg_titles s ON s.id = p.subtitle_id
WHERE p.start_utc < @to_utc AND p.start_utc >= CAST(@from_utc AS INTEGER) - 86400000
  AND (p.stop_utc IS NULL OR p.stop_utc > @from_utc)
  AND p.epg_channel_id IN (sqlc.slice('channel_ids'))
ORDER BY p.epg_channel_id, p.start_utc, p.id;

-- name: GuideRunningProgrammes :many
-- The programmes running at now_utc: begun in the last 24 hours and not ended (an unknown end is
-- open). Of overlapping ones the guide shows the one begun last (09 4).
SELECT p.id, p.epg_channel_id, p.start_utc, p.stop_utc, p.flags, p.title_id, p.title_norm, p.categories, p.is_new,
       p.icon_url, t.text AS title, s.text AS subtitle
FROM epg_programmes p
JOIN epg_titles t ON t.id = p.title_id
LEFT JOIN epg_titles s ON s.id = p.subtitle_id
WHERE p.start_utc <= @now_utc AND p.start_utc > @now_utc - 86400000
  AND (p.stop_utc IS NULL OR p.stop_utc > @now_utc)
  AND p.epg_channel_id IN (sqlc.slice('channel_ids'))
ORDER BY p.epg_channel_id, p.start_utc, p.id;

-- name: GuideNextProgrammes :many
-- The first programme of each channel that begins after now_utc, within 24 hours (09 8.2).
SELECT p.id, p.epg_channel_id, p.start_utc, p.stop_utc, p.flags, p.title_id, p.title_norm, p.categories, p.is_new,
       p.icon_url, t.text AS title, s.text AS subtitle
FROM epg_programmes p
JOIN epg_titles t ON t.id = p.title_id
LEFT JOIN epg_titles s ON s.id = p.subtitle_id
WHERE p.start_utc = (SELECT min(q.start_utc) FROM epg_programmes q
                     WHERE q.epg_channel_id = p.epg_channel_id
                       AND q.start_utc > @now_utc AND q.start_utc < @now_utc + 86400000)
  AND p.epg_channel_id IN (sqlc.slice('channel_ids'))
ORDER BY p.epg_channel_id, p.id;

-- name: GuideProgrammesStarting :many
-- The programmes of the channels that begin in [from, to), by start (the row "Demnaechst" and the
-- genres of the start page).
SELECT p.id, p.epg_channel_id, p.start_utc, p.stop_utc, p.flags, p.title_id, p.title_norm, p.categories, p.is_new,
       p.icon_url, t.text AS title, s.text AS subtitle
FROM epg_programmes p
JOIN epg_titles t ON t.id = p.title_id
LEFT JOIN epg_titles s ON s.id = p.subtitle_id
WHERE @lim > 0 AND p.start_utc >= @from_utc AND p.start_utc < @to_utc
  AND p.epg_channel_id IN (sqlc.slice('channel_ids'))
ORDER BY p.start_utc, p.epg_channel_id, p.id
LIMIT @lim;

-- name: GuideProgrammesAt :many
-- The programmes of one EPG channel that begin at start_utc; programmeRef picks one by its title
-- (09 6.2, 8.3). With every field of the details.
SELECT p.id, p.epg_channel_id, p.start_utc, p.stop_utc, p.flags, p.title_id, p.title_norm, p.categories, p.is_new,
       p.icon_url, t.text AS title, s.text AS subtitle, p.description, p.episode_ns, p.episode_onscreen,
       p.ext_prog_id, p.year
FROM epg_programmes p
JOIN epg_titles t ON t.id = p.title_id
LEFT JOIN epg_titles s ON s.id = p.subtitle_id
WHERE p.epg_channel_id = @epg_channel_id AND p.start_utc = @start_utc
ORDER BY p.id;

-- name: GuideTitleAirings :many
-- Further airings of a title on the channels, by start (LiveProgramme.moreAirings).
SELECT p.id, p.epg_channel_id, p.start_utc, p.stop_utc, p.flags, p.title_id, p.title_norm, p.categories, p.is_new,
       p.icon_url, t.text AS title, s.text AS subtitle
FROM epg_programmes p
JOIN epg_titles t ON t.id = p.title_id
LEFT JOIN epg_titles s ON s.id = p.subtitle_id
WHERE @lim > 0 AND p.title_id = @title_id AND p.start_utc >= @from_utc AND p.start_utc < @to_utc
  AND p.epg_channel_id IN (sqlc.slice('channel_ids'))
ORDER BY p.start_utc, p.epg_channel_id, p.id
LIMIT @lim;

-- name: GuideHasProgrammes :one
-- Whether any of the channels has a programme at all (LiveHome.epgAvailable).
SELECT EXISTS (SELECT 1 FROM epg_programmes WHERE epg_channel_id IN (sqlc.slice('channel_ids'))) AS has;
