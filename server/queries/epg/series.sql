-- The programmes of the series rules in epg.db (package store/epgq, concept 28 stage 6, 09 7.1 to 7.3,
-- 11-dvr.md 2.1; owner: package live/epg, series.go, P4). A series takes the programmes whose
-- normalised title equals its own in full (no part of a word, no similar title); Go passes the EPG
-- channels of the channels of the rule as ids. Every sqlc.slice comes after the other parameters.
-- Times are Unix milliseconds in the time of the source (without the shift of a mapping).

-- name: SeriesProgrammes :many
-- The programmes with the normalised title that begin in [from, to) on the EPG channels, with the
-- episode marks (09 7.1) and the rerun mark of the source (previously-shown, 09 4). The import writes
-- the normalised title of a programme as text_norm of its title, so the query runs on the index
-- epg_titles_norm and then epg_programmes_title_start (review L-6, no new index): CROSS JOIN keeps
-- the titles outside, and the unary + keeps the channels off the index epg_programmes_channel_start.
SELECT p.epg_channel_id, p.start_utc, p.stop_utc, p.title_norm, t.text AS title, s.text AS subtitle, p.episode_ns,
       p.episode_onscreen, p.ext_prog_id, p.is_rerun
FROM epg_titles t
CROSS JOIN epg_programmes p ON p.title_id = t.id
LEFT JOIN epg_titles s ON s.id = p.subtitle_id
WHERE t.kind = 'title' AND t.text_norm = @title_norm
  AND p.title_norm = @title_norm AND p.start_utc >= @from_utc AND p.start_utc < @to_utc
  AND +p.epg_channel_id IN (sqlc.slice('channel_ids'))
ORDER BY p.start_utc, p.epg_channel_id, p.id;

-- name: SeriesRerunChannels :many
-- The EPG channels whose programme data mark at least one programme as a rerun: only there "nur
-- Erstausstrahlungen" can work (11 2.1, 14 LD-02).
SELECT c.id
FROM epg_channels c
WHERE c.id IN (sqlc.slice('channel_ids'))
  AND EXISTS (SELECT 1 FROM epg_programmes p WHERE p.epg_channel_id = c.id AND p.is_rerun = 1)
ORDER BY c.id;
