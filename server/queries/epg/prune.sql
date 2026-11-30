-- The cleanup of epg.db (package store/epgq, concept 28 stage 2, 09 11; owner: package
-- live/epg, prune.go): a task of jobs.prune, 500 rows per transaction.

-- name: PruneEPGProgrammesEnded :execrows
-- Programmes that ended before the lookback (09 2.7).
DELETE FROM epg_programmes WHERE id IN (
    SELECT o.id FROM epg_programmes AS o WHERE o.stop_utc < @before LIMIT 500
);

-- name: PruneEPGProgrammesOpen :execrows
-- Programmes without an end that started before the lookback.
DELETE FROM epg_programmes WHERE id IN (
    SELECT o.id FROM epg_programmes AS o WHERE o.stop_utc IS NULL AND o.start_utc < @before LIMIT 500
);

-- name: PruneEPGMaxTitleID :one
SELECT CAST(COALESCE(MAX(id), 0) AS INTEGER) FROM epg_titles;

-- name: PruneEPGTitles :execrows
-- Titles and episode titles without a programme in the id range (@after, @upto]. Nothing goes
-- while an import has staged rows: the stage refers to its titles by text, and an import may
-- start between the check of the running imports and this statement.
DELETE FROM epg_titles WHERE id IN (
    SELECT t.id FROM epg_titles AS t
    WHERE t.id > @after AND t.id <= @upto
      AND NOT EXISTS (SELECT 1 FROM epg_programmes AS p WHERE p.title_id = t.id)
      AND NOT EXISTS (SELECT 1 FROM epg_programmes AS p WHERE p.subtitle_id = t.id)
      AND NOT EXISTS (SELECT 1 FROM epg_stage)
);
