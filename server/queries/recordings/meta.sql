-- The metadata of the TV recordings (concept 32 package 5a, sections 10 and 12; package recording
-- only, store/recordingq). Times are Unix milliseconds in UTC. Package metadata returns what it
-- found, these queries store it. No query touches items, media_files or tracks (CLAUDE.md rule 2).
-- Plain ASCII.

-- name: ListDueRecordingMatches :many
-- The recordings the job recording.match tries now (section 10.1): of the running mode (a copy never
-- matches a recording of the other origin, section 17.2), not being deleted, no marker, with a
-- programme (an instant recording without one is never matched automatically, section 10.2), and
-- without a match yet: never tried (the order), not tried since its end (the end without a match), or
-- tried a day ago or longer and ended at most seven days ago (daily). An automatic match that is
-- incomplete (a series without season and episode, or no age rating) is tried again the same way
-- after the end (decision of the coordinator on 10.2, H-1); a complete one, manual and manual_none
-- never. skip: the rows the run tried already (a JSON array), so a page of rows that could not be
-- stored does not end the run. The oldest broadcast first.
SELECT r.id, r.kind, r.rule_id, r.title, r.subtitle, r.season, r.episode, r.categories, r.year, r.series_key,
       r.series_id, m.match, m.tried_at
FROM recordings AS r
LEFT JOIN recording_meta AS m ON m.recording_id = r.id
WHERE r.sandbox_origin = @sandbox_origin AND r.deleting = 0 AND r.cancelled_marker = 0
  AND r.programme_start IS NOT NULL AND r.title IS NOT NULL
  AND (r.ended_at IS NULL OR r.ended_at >= @ended_since)
  AND r.id NOT IN (SELECT j.value FROM json_each(@skip) AS j)
  AND (m.recording_id IS NULL
       OR (m.match = 'none' AND m.tried_at IS NULL)
       OR ((m.match = 'none'
            OR (m.match = 'auto' AND (r.age_rating IS NULL OR (m.media = 'show' AND (m.season IS NULL OR m.episode IS NULL)))))
           AND r.ended_at IS NOT NULL AND (m.tried_at IS NULL OR m.tried_at < r.ended_at OR m.tried_at <= @tried_before)))
ORDER BY r.air_start, r.id
LIMIT @page;

-- name: GetRecordingMeta :one
SELECT * FROM recording_meta WHERE recording_id = @recording_id;

-- name: ListRecordingMetaOf :many
-- The metadata of the recordings of a page, by row id (a JSON array).
SELECT * FROM recording_meta WHERE recording_id IN (SELECT j.value FROM json_each(@ids) AS j);

-- name: UpsertRecordingMeta :exec
INSERT INTO recording_meta (recording_id, match, media, tmdb_id, tvdb_id, imdb_id, original_title, year, texts, genres,
    cast_names, certifications, season, episode, episode_texts, tried_at, updated_at)
VALUES (@recording_id, @match, @media, @tmdb_id, @tvdb_id, @imdb_id, @original_title, @year, @texts, @genres,
    @cast_names, @certifications, @season, @episode, @episode_texts, @tried_at, @now)
ON CONFLICT (recording_id) DO UPDATE SET match = excluded.match, media = excluded.media, tmdb_id = excluded.tmdb_id,
    tvdb_id = excluded.tvdb_id, imdb_id = excluded.imdb_id, original_title = excluded.original_title, year = excluded.year,
    texts = excluded.texts, genres = excluded.genres, cast_names = excluded.cast_names,
    certifications = excluded.certifications, season = excluded.season, episode = excluded.episode,
    episode_texts = excluded.episode_texts, tried_at = excluded.tried_at, updated_at = excluded.updated_at;

-- name: TouchRecordingMatch :exec
-- A try that found nothing to change keeps what is there and only notes when it ran.
UPDATE recording_meta SET tried_at = @now WHERE recording_id = @recording_id;

-- name: SetRecordingAgeRating :execrows
-- The minimum age from a match, a correction or a new rating country (section 9.3); NULL is unknown.
UPDATE recordings SET age_rating = @age_rating WHERE id = @id AND age_rating IS NOT @age_rating;

-- name: SetRecordingSeriesKey :execrows
-- A recording matched as a series is serial ("serienartig") (K32-T-55): it gets the group of its programme data
-- when it had none. The key itself still comes from the programme data.
UPDATE recordings SET series_key = @series_key WHERE id = @id AND series_key IS NULL;

-- name: GetRecordingMatchKey :one
-- What the group key of a recording is made of (seriesKey) and what makes it serial without a match
-- (K32-T-55), by row id; deleting: a row being deleted is not matched.
SELECT series_id, title, series_key, deleting, rule_id, kind, episode_id, season, episode, subtitle, categories
FROM recordings WHERE id = @id;

-- name: ClearRecordingSeriesKey :execrows
-- A recording that was serial only through a series match loses its group again (H-5).
UPDATE recordings SET series_key = NULL WHERE id = @id AND series_key IS NOT NULL;

-- name: DeleteRecordingImages :exec
DELETE FROM recording_images WHERE recording_id = @recording_id;

-- name: InsertRecordingImage :exec
INSERT INTO recording_images (recording_id, kind, source) VALUES (@recording_id, @kind, @source);

-- name: ListRecordingImagesOf :many
SELECT kind, source FROM recording_images WHERE recording_id = @recording_id ORDER BY kind;

-- name: ListRecordingImageKindsOf :many
-- The kinds of images of the recordings of a page, by row id (a JSON array).
SELECT recording_id, kind FROM recording_images WHERE recording_id IN (SELECT j.value FROM json_each(@ids) AS j)
ORDER BY recording_id, kind;

-- name: GetRecordingImage :one
SELECT source FROM recording_images WHERE recording_id = @recording_id AND kind = @kind;

-- name: ListRecordingImageSources :many
-- Every image a recording still names: the upkeep removes the others from the cache.
SELECT DISTINCT source FROM recording_images ORDER BY source;

-- name: ListRecordingMatchEpisodes :many
-- Season and episode of a series match (section 7.7), by row id (a JSON array).
SELECT recording_id, season, episode FROM recording_meta
WHERE match IN ('auto', 'manual') AND season IS NOT NULL AND recording_id IN (SELECT j.value FROM json_each(@ids) AS j);

-- name: ListRecordingCertifications :many
-- The certifications of every match, for a new rating country (section 9.3).
SELECT recording_id, certifications FROM recording_meta WHERE match IN ('auto', 'manual') AND recording_id > @after_id
ORDER BY recording_id LIMIT @page;
