-- Live TV settings (package store/liveq, concept 28, 07-datenmodell.md 3.1; owner: package live,
-- getLiveConfig and updateLiveConfig). One row, id 1, seeded by migration 00087. Times are Unix
-- milliseconds.

-- name: GetLiveConfig :one
SELECT * FROM live_config WHERE id = 1;

-- name: UpdateLiveConfig :exec
-- The epg_* columns are the guide window and the programme images of stage 2 (migration 00094).
-- ring_budget_mb NULL: an eighth of the memory, at most 512 MB (04 14.3). The reception columns are
-- stage 3 (migration 00096): default_schedule_id only with 'scheduled', idle_check_hours NULL is no
-- checks. The timeshift columns are stage 4 (migration 00098): timeshift_cap_bytes NULL is the
-- factory cap of the location (live_storage.cap_bytes of the row timeshift, W-7). The dvr_* columns
-- and default_quota_bytes are stage 5 (migration 00099): dvr_retention_suggestion NULL is "until I
-- delete", dvr_max_concurrent NULL is no limit.
UPDATE live_config
SET max_ingests = @max_ingests, ring_budget_mb = sqlc.narg('ring_budget_mb'), grace_seconds = @grace_seconds,
    max_sessions = @max_sessions, transcode_share_pct = @transcode_share_pct,
    alert_after_minutes = @alert_after_minutes, alert_used_only = @alert_used_only,
    epg_days = @epg_days, epg_lookback_hours = @epg_lookback_hours, epg_images = @epg_images,
    default_strategy = @default_strategy, default_schedule_id = sqlc.narg('default_schedule_id'),
    preload_global = @preload_global, preload_per_direction = @preload_per_direction, preload_max = @preload_max,
    automatic_keep = @automatic_keep, automatic_favorites = @automatic_favorites,
    idle_check_hours = sqlc.narg('idle_check_hours'), idle_check_others = @idle_check_others,
    timeshift_max_minutes = @timeshift_max_minutes, timeshift_cap_bytes = sqlc.narg('timeshift_cap_bytes'),
    dvr_pre_minutes = @dvr_pre_minutes, dvr_post_minutes = @dvr_post_minutes,
    dvr_retention_suggestion = sqlc.narg('dvr_retention_suggestion'), dvr_instant_max_hours = @dvr_instant_max_hours,
    dvr_follow_epg = @dvr_follow_epg, dvr_warmup_seconds = @dvr_warmup_seconds,
    dvr_max_concurrent = sqlc.narg('dvr_max_concurrent'), default_quota_bytes = @default_quota_bytes, updated_at = @now
WHERE id = 1;
