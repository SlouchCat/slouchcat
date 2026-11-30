-- The import of the programme data into epg.db (package store/epgq, concept 28 stage 2, 09 3,
-- 07-datenmodell.md 3.7; owner: package live/epg, import.go and db.go). Times are Unix
-- milliseconds. A run fills epg_stage and swaps it in per EPG channel and time window: old or new
-- per channel, never a mix (09 3.5).

-- name: ImpUpsertChannel :one
INSERT INTO epg_channels (source_id, xmltv_id, display_names, name_norm, icon_url, last_seen_at)
VALUES (@source_id, @xmltv_id, @display_names, @name_norm, sqlc.narg('icon_url'), @now)
ON CONFLICT (source_id, xmltv_id) DO UPDATE
SET display_names = excluded.display_names, name_norm = excluded.name_norm, icon_url = excluded.icon_url,
    last_seen_at = excluded.last_seen_at
RETURNING id;

-- name: ImpEnsureChannel :one
-- A channel the mapping names before the file declares it (09 3.3 point 3); its names follow when
-- the file declares it.
INSERT INTO epg_channels (source_id, xmltv_id, display_names, name_norm, last_seen_at)
VALUES (@source_id, @xmltv_id, '[]', '', @now)
ON CONFLICT (source_id, xmltv_id) DO UPDATE SET xmltv_id = excluded.xmltv_id
RETURNING id;

-- name: ImpListChannels :many
SELECT id, xmltv_id FROM epg_channels WHERE source_id = @source_id;

-- name: ImpClearStage :execrows
DELETE FROM epg_stage WHERE source_id = @source_id;

-- name: ImpClearAllStage :execrows
DELETE FROM epg_stage;

-- name: ImpInsertStage :exec
INSERT INTO epg_stage (source_id, epg_channel_id, start_utc, stop_utc, flags, title, subtitle, title_norm, description,
                       categories, episode_ns, episode_onscreen, ext_prog_id, is_new, is_rerun, year, icon_url)
VALUES (@source_id, @epg_channel_id, @start_utc, sqlc.narg('stop_utc'), @flags, @title, sqlc.narg('subtitle'), @title_norm,
        sqlc.narg('description'), sqlc.narg('categories'), sqlc.narg('episode_ns'), sqlc.narg('episode_onscreen'),
        sqlc.narg('ext_prog_id'), @is_new, @is_rerun, sqlc.narg('year'), sqlc.narg('icon_url'));

-- name: ImpInsertTitle :exec
-- The title dictionary grows while the stage fills; a title without programmes is removed by the
-- cleanup (prune.sql), never while an import runs.
INSERT INTO epg_titles (kind, text, text_norm) VALUES (@kind, @text, @text_norm)
ON CONFLICT (kind, text) DO NOTHING;

-- name: ImpStageChannels :many
-- The window of every staged EPG channel: [first start, last start] (09 3.5).
SELECT epg_channel_id, COUNT(*) AS rows_staged, CAST(MIN(start_utc) AS INTEGER) AS first_start,
       CAST(MAX(start_utc) AS INTEGER) AS last_start
FROM epg_stage WHERE source_id = @source_id GROUP BY epg_channel_id ORDER BY epg_channel_id;

-- name: ImpCountStage :one
-- The staged programmes starting in [@from, @to] (the check against shrinking, 09 3.6).
SELECT COUNT(*) FROM epg_stage WHERE source_id = @source_id AND start_utc >= @from_utc AND start_utc <= @to_utc;

-- name: ImpCountProgrammes :many
-- The stored programmes per EPG channel of a source starting in [@from, @to].
SELECT p.epg_channel_id, COUNT(*) AS n FROM epg_programmes AS p
JOIN epg_channels AS c ON c.id = p.epg_channel_id
WHERE c.source_id = @source_id AND p.start_utc >= @from_utc AND p.start_utc <= @to_utc
GROUP BY p.epg_channel_id;

-- name: ImpDeleteWindow :execrows
DELETE FROM epg_programmes WHERE epg_channel_id = @epg_channel_id AND start_utc >= @lo AND start_utc <= @hi;

-- name: ImpSwapWindow :execrows
-- The staged programmes of one EPG channel in [@lo, @hi] with the ids of their titles.
INSERT INTO epg_programmes (epg_channel_id, start_utc, stop_utc, flags, title_id, subtitle_id, title_norm, description,
                            categories, episode_ns, episode_onscreen, ext_prog_id, is_new, is_rerun, year, icon_url)
SELECT s.epg_channel_id, s.start_utc, s.stop_utc, s.flags, t.id, u.id, s.title_norm, s.description,
       s.categories, s.episode_ns, s.episode_onscreen, s.ext_prog_id, s.is_new, s.is_rerun, s.year, s.icon_url
FROM epg_stage AS s
JOIN epg_titles AS t ON t.kind = 'title' AND t.text = s.title
LEFT JOIN epg_titles AS u ON u.kind = 'subtitle' AND u.text = s.subtitle
WHERE s.source_id = @source_id AND s.epg_channel_id = @epg_channel_id AND s.start_utc >= @lo AND s.start_utc <= @hi
ORDER BY s.start_utc;

-- name: ImpSourceStats :many
-- LiveEpgSource.counts and until per source.
SELECT c.source_id, COUNT(DISTINCT c.id) AS channels, COUNT(p.id) AS programmes,
       CAST(COALESCE(MAX(COALESCE(p.stop_utc, p.start_utc)), 0) AS INTEGER) AS until_utc
FROM epg_channels AS c LEFT JOIN epg_programmes AS p ON p.epg_channel_id = c.id
GROUP BY c.source_id;

-- name: ImpSourceIDs :many
-- Every source id epg.db holds rows of (the check at the start, RD-23).
SELECT source_id FROM epg_channels UNION SELECT source_id FROM epg_stage;

-- name: ImpDeleteSourceProgrammes :execrows
-- The programmes of a deleted source, 500 per transaction.
DELETE FROM epg_programmes WHERE id IN (
    SELECT p.id FROM epg_programmes AS p JOIN epg_channels AS c ON c.id = p.epg_channel_id
    WHERE c.source_id = @source_id LIMIT 500
);

-- name: ImpDeleteSourceChannels :execrows
-- After its programmes: the EPG channels of a deleted source (the suggestions go with them).
DELETE FROM epg_channels WHERE source_id = @source_id;
