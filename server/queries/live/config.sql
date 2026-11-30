-- Live TV settings (package store/liveq, concept 28, 07-datenmodell.md 3.1; owner: package live,
-- getLiveConfig and updateLiveConfig). One row, id 1, seeded by migration 00087. Times are Unix
-- milliseconds.

-- name: GetLiveConfig :one
SELECT * FROM live_config WHERE id = 1;

-- name: UpdateLiveConfig :exec
-- The epg_* columns are the guide window and the programme images of stage 2 (migration 00094).
-- ring_budget_mb NULL: an eighth of the memory, at most 512 MB (04 14.3).
UPDATE live_config
SET max_ingests = @max_ingests, ring_budget_mb = sqlc.narg('ring_budget_mb'), grace_seconds = @grace_seconds,
    max_sessions = @max_sessions, transcode_share_pct = @transcode_share_pct,
    alert_after_minutes = @alert_after_minutes, alert_used_only = @alert_used_only,
    epg_days = @epg_days, epg_lookback_hours = @epg_lookback_hours, epg_images = @epg_images, updated_at = @now
WHERE id = 1;
