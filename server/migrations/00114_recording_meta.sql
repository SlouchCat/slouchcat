-- The metadata of the TV recordings, package 5a of concept 32 (sections 10 and 12): what the match
-- with the metadata services (TMDB through package metadata) found for a recording, and the images it
-- names. Times are Unix milliseconds in UTC. Package recording is the only reader and writer
-- (store/recordingq); package metadata returns its results and writes nothing here (K32-T-41).
--
-- recording_meta: at most one row per recording, gone with it (ON DELETE CASCADE).
--
--   * match: the kind of the assignment (K32-T-42, K32-T-44): none (no match yet, or no unique
--     one), auto (a unique match of the job recording.match), manual (set by hand) or manual_none
--     (removed by hand). manual and manual_none are never replaced by the job; auto only by another
--     unique match.
--   * media, tmdb_id, tvdb_id, imdb_id: film (movie) or series (show) and the ids the services
--     know it by (IMDb only from TMDB's mapping, section 10.1). Set exactly for auto and manual.
--   * original_title, year, texts, genres, cast_names, certifications: what section 10.3 keeps:
--     texts is a JSON object per text language of the server ({"de": {"title", "overview"}}),
--     genres a JSON array of objects with the names per language, cast_names a JSON array of names,
--     certifications a JSON object per rating country (ISO 3166-1) with the certificate as
--     delivered. The minimum age derived from it (ADR 0034) lives in recordings.age_rating, the one
--     column of the visibility rule (visible_recordings, section 9.3).
--   * season, episode, episode_texts: the episode of a series match, when it was found; its texts per
--     language like texts. Season and episode take part in the comparison of the episodes of the
--     series rules (section 7.7); the group key of the recording stays from the programme data
--     (K32-T-55).
--   * tried_at: the last try of the job (the order, the end without a match, then daily for at most
--     seven days after the end, section 10.1). Empty before the first try.
--
-- recording_images: per recording and kind (poster, backdrop, still) the image of the match, named by
-- its path at TMDB: a handle for package metadata, which fetches, scales and keeps the image in the
-- cache below the server's cache folder (never in the recording folder) once per path, however many
-- recordings name it (K32-T-43). The path never leaves the server: viewers get the image through
-- getLiveRecordingImage. Images of the programme data (icon) are never stored (section 10.4).

-- +goose Up
-- +goose NO TRANSACTION
PRAGMA foreign_keys=OFF;
BEGIN;

CREATE TABLE recording_meta (
    recording_id   INTEGER PRIMARY KEY REFERENCES recordings (id) ON DELETE CASCADE,
    match          TEXT    NOT NULL CHECK (match IN ('none', 'auto', 'manual', 'manual_none')),
    media          TEXT    CHECK (media IS NULL OR media IN ('movie', 'show')),
    tmdb_id        INTEGER CHECK (tmdb_id IS NULL OR tmdb_id > 0),
    tvdb_id        INTEGER CHECK (tvdb_id IS NULL OR tvdb_id > 0),
    imdb_id        TEXT    CHECK (imdb_id IS NULL OR length(imdb_id) BETWEEN 1 AND 32),
    original_title TEXT    CHECK (original_title IS NULL OR length(original_title) BETWEEN 1 AND 65536),
    year           INTEGER CHECK (year IS NULL OR year BETWEEN 1000 AND 9999),
    texts          TEXT    NOT NULL DEFAULT '{}' CHECK (json_valid(texts) AND json_type(texts) = 'object'),
    genres         TEXT    NOT NULL DEFAULT '[]' CHECK (json_valid(genres) AND json_type(genres) = 'array'),
    cast_names     TEXT    NOT NULL DEFAULT '[]' CHECK (json_valid(cast_names) AND json_type(cast_names) = 'array'),
    certifications TEXT    NOT NULL DEFAULT '{}' CHECK (json_valid(certifications) AND json_type(certifications) = 'object'),
    season         INTEGER CHECK (season IS NULL OR season BETWEEN 1 AND 9999),
    episode        INTEGER CHECK (episode IS NULL OR episode BETWEEN 1 AND 99999),
    episode_texts  TEXT    NOT NULL DEFAULT '{}' CHECK (json_valid(episode_texts) AND json_type(episode_texts) = 'object'),
    tried_at       INTEGER,
    updated_at     INTEGER NOT NULL,
    CHECK ((match IN ('auto', 'manual')) = (media IS NOT NULL AND tmdb_id IS NOT NULL)),
    CHECK ((season IS NULL) = (episode IS NULL)),
    CHECK (season IS NULL OR media = 'show')
) STRICT;

CREATE TABLE recording_images (
    recording_id INTEGER NOT NULL REFERENCES recordings (id) ON DELETE CASCADE,
    kind         TEXT    NOT NULL CHECK (kind IN ('poster', 'backdrop', 'still')),
    source       TEXT    NOT NULL CHECK (length(source) BETWEEN 2 AND 255),
    PRIMARY KEY (recording_id, kind)
) STRICT;

-- The upkeep keeps the images some recording still names (recording.maintain).
CREATE INDEX recording_images_source ON recording_images (source);

COMMIT;
PRAGMA foreign_key_check;
PRAGMA foreign_keys=ON;
