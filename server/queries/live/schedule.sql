-- Refresh of live TV sources on a schedule and the held back list (package store/liveq, concept 28
-- stage 1b, 07-datenmodell.md 3.2 and 7.3; owner: package live/catalog). Times are Unix
-- milliseconds.

-- name: SetLiveSourceRefresh :exec
-- The interval of a source (NULL: by hand only), the minute of the day it aims at and its next run.
UPDATE live_sources
SET refresh_minutes = sqlc.narg('refresh_minutes'), refresh_at_minute = sqlc.narg('refresh_at_minute'),
    next_refresh_at = sqlc.narg('next_refresh_at'), updated_at = @now
WHERE id = @id;

-- name: SetLiveSourceNextRefresh :exec
-- The next run after a run ended (the interval counts from its end); NULL without an interval.
UPDATE live_sources
SET next_refresh_at = CASE WHEN refresh_minutes IS NULL THEN NULL ELSE sqlc.narg('next_refresh_at') END
WHERE id = @id;

-- name: ListDueLiveSources :many
-- The planner livetv.sources.poll: the enabled sources with an interval whose next run is due until
-- @until, through the partial index live_sources_due.
SELECT id, next_refresh_at
FROM live_sources
WHERE enabled = 1 AND refresh_minutes IS NOT NULL AND next_refresh_at <= @until
ORDER BY next_refresh_at, id;

-- name: SetLiveSourceImportHeld :exec
-- Why a run was held back (07 7.3 step 3), next to its counters.
UPDATE live_source_imports
SET counters = json_set(counters, '$.held_kind', CAST(@kind AS TEXT), '$.held_before', CAST(@before AS INTEGER),
                        '$.held_after', CAST(@after AS INTEGER))
WHERE id = @id;

-- name: LatestLiveSourceRunBefore :one
-- The newest run of a source (no preview) before run @before: only the newest held run is taken
-- over (interpretation B-8).
SELECT id
FROM live_source_imports
WHERE source_id = @source_id AND outcome <> 'preview' AND id < @before
ORDER BY id DESC
LIMIT 1;
