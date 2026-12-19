-- TV recordings («Aufnahmen»), package 3a of concept 32 (sections 7.7 and 12): what the reader of the
-- programme data keeps of a programme beyond title, subtitle and description (K32-T-33). The guide does
-- not show it; the recordings use it (finding episodes, matching metadata, the recording's own copy).
--
--   * season, episode: from episode-num xmltv_ns (zero-based in the file, one-based here) or, without
--     it, from episode-num onscreen when it reads safely as «S02E05» or «2x05».
--   * episode_id, series_id: from episode-num dd_progid; series_id is the part before the dot,
--     episode_id the whole id, only when it has an episode part that is not all zeros.
--   * categories: the category elements in the order of the file, a JSON array.
--   * year: the year of date, four digits.
--
-- Every column may be empty; existing rows keep every value and get empty ones (the next load fills
-- them). No index: the queries read the programmes of one programme channel by start, like before.

-- +goose Up
-- +goose NO TRANSACTION
PRAGMA foreign_keys=OFF;
BEGIN;

ALTER TABLE live_programmes ADD COLUMN season INTEGER
    CHECK (season IS NULL OR season BETWEEN 1 AND 9999);

ALTER TABLE live_programmes ADD COLUMN episode INTEGER
    CHECK (episode IS NULL OR episode BETWEEN 1 AND 99999);

ALTER TABLE live_programmes ADD COLUMN episode_id TEXT
    CHECK (episode_id IS NULL OR length(episode_id) BETWEEN 1 AND 128);

ALTER TABLE live_programmes ADD COLUMN series_id TEXT
    CHECK (series_id IS NULL OR length(series_id) BETWEEN 1 AND 128);

ALTER TABLE live_programmes ADD COLUMN categories TEXT
    CHECK (categories IS NULL OR (json_valid(categories) AND json_type(categories) = 'array'));

ALTER TABLE live_programmes ADD COLUMN year INTEGER
    CHECK (year IS NULL OR year BETWEEN 1000 AND 9999);

COMMIT;
PRAGMA foreign_key_check;
PRAGMA foreign_keys=ON;
