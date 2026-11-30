-- The programme search and the programme images in epg.db (package store/epgq, concept 28 stage
-- 2, 09 8.4 and 9; owner: package live/epg, search.go and images.go). The search reads the title
-- dictionary through its FTS5 index (titles and episode titles only, Z-4); the expression is built
-- from plain strings by package live/epg, never from the input as it is. Times as in guide.sql.

-- name: GuideSearchTitleIDs :many
-- Titles and episode titles that match the FTS5 expression, best first.
SELECT CAST(rowid AS INTEGER) AS id
FROM epg_titles_fts
WHERE text MATCH @expr
ORDER BY rank
LIMIT @lim;

-- name: GuideProgrammesOfTitles :many
-- The programmes of the channels whose title or episode title is one of the ids, that begin in
-- [from, to) and have not ended at now_utc (an unknown end is open), by start.
SELECT p.id, p.epg_channel_id, p.start_utc, p.stop_utc, p.flags, p.title_id, p.title_norm, p.categories, p.is_new,
       p.icon_url, t.text AS title, s.text AS subtitle
FROM epg_programmes p
JOIN epg_titles t ON t.id = p.title_id
LEFT JOIN epg_titles s ON s.id = p.subtitle_id
WHERE @lim > 0 AND p.start_utc >= @from_utc AND p.start_utc < @to_utc
  AND (p.stop_utc IS NULL OR p.stop_utc > CAST(@now_utc AS INTEGER))
  AND (p.title_id IN (sqlc.slice('title_ids')) OR p.subtitle_id IN (sqlc.slice('subtitle_ids')))
  AND p.epg_channel_id IN (sqlc.slice('channel_ids'))
ORDER BY p.start_utc, p.epg_channel_id, p.id
LIMIT @lim;

-- name: GuideProgrammesOfGenre :many
-- The programmes of the channels with the genre (a category as delivered, compared without case),
-- that begin in [from, to) and have not ended at now_utc, by start. categories holds up to 10
-- values separated by U+001F.
SELECT p.id, p.epg_channel_id, p.start_utc, p.stop_utc, p.flags, p.title_id, p.title_norm, p.categories, p.is_new,
       p.icon_url, t.text AS title, s.text AS subtitle
FROM epg_programmes p
JOIN epg_titles t ON t.id = p.title_id
LEFT JOIN epg_titles s ON s.id = p.subtitle_id
WHERE @lim > 0 AND p.start_utc >= @from_utc AND p.start_utc < @to_utc
  AND (p.stop_utc IS NULL OR p.stop_utc > CAST(@now_utc AS INTEGER))
  AND p.categories IS NOT NULL
  AND instr(char(31) || lower(p.categories) || char(31), char(31) || lower(CAST(@genre AS TEXT)) || char(31)) > 0
  AND p.epg_channel_id IN (sqlc.slice('channel_ids'))
ORDER BY p.start_utc, p.epg_channel_id, p.id
LIMIT @lim;

-- name: GuideImage :one
-- The state of a programme image by the SHA-256 of its address (09 9).
SELECT url_sha256, state, bytes, fetched_at, retry_after FROM epg_images WHERE url_sha256 = @url_sha256;

-- name: GuideImagesOK :many
-- The stored images among the keys (cards of the search and the start page).
SELECT url_sha256 FROM epg_images WHERE state = 'ok' AND url_sha256 IN (sqlc.slice('keys'));

-- name: GuideSetImage :exec
-- Stores the outcome of a fetch: ok with its bytes, or failed with the time of the next try.
INSERT INTO epg_images (url_sha256, url, state, bytes, fetched_at, retry_after)
VALUES (@url_sha256, @url, @state, @bytes, @fetched_at, @retry_after)
ON CONFLICT (url_sha256) DO UPDATE SET url = excluded.url, state = excluded.state, bytes = excluded.bytes,
    fetched_at = excluded.fetched_at, retry_after = excluded.retry_after;

-- name: GuideImageChannels :many
-- The EPG channels whose programmes name the stored image of a key: getLiveProgrammeImage serves
-- it only when one of them is the programme data of a channel the profile sees.
SELECT DISTINCT c.source_id, c.xmltv_id
FROM epg_images i
JOIN epg_programmes p ON p.icon_url = i.url
JOIN epg_channels c ON c.id = p.epg_channel_id
WHERE i.url_sha256 = @url_sha256 AND i.state = 'ok';

-- name: GuideImageStates :many
-- Every programme image with its state, oldest fetch first (the cleanup of the images).
SELECT url_sha256, state, bytes, fetched_at FROM epg_images ORDER BY fetched_at, url_sha256;

-- name: GuideIconURLs :many
-- Every address of a programme image that a programme still names.
SELECT DISTINCT icon_url FROM epg_programmes WHERE icon_url IS NOT NULL;

-- name: GuideDeleteImage :exec
DELETE FROM epg_images WHERE url_sha256 = @url_sha256;
