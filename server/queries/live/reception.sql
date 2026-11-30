-- The reads of the reception core (concept 28 stage 3, 04 6.1 to 6.3, package live reception*.go):
-- the strategies in force, the windows of the schedules, the settings of the reception, the use of
-- the channels for "automatisch" and the switch of the sources. Reads only; the catalogue writes
-- (schedules.sql, channels_admin.sql, config.sql). No address, credential or programme title.

-- name: GetLiveReceptionConfig :one
-- The default strategy and the settings of "automatisch" and preloading (live_config, 00096).
SELECT default_strategy, CAST(coalesce(default_schedule_id, 0) AS INTEGER) AS default_schedule_id,
       preload_global, automatic_keep, automatic_favorites
FROM live_config WHERE id = 1;

-- name: ListLiveReceptionChannels :many
-- The visible channels whose strategy in force is not "bei Bedarf": their own strategy, or the
-- default when they have none (strategy NULL). switched: an entry of the channel comes from a source
-- whose switch "Vorladen fuer Sender dieser Quelle" is on (only "automatisch" needs it, 04 6.1);
-- first_source_id: the source of its first entry (the staggered start after a restart, 04 5.3).
SELECT c.id, CAST(coalesce(c.number, 0) AS INTEGER) AS number,
       CAST(coalesce(c.strategy, cfg.default_strategy) AS TEXT) AS strategy,
       CAST(CASE WHEN c.strategy IS NULL THEN coalesce(cfg.default_schedule_id, 0)
                 ELSE coalesce(c.schedule_id, 0) END AS INTEGER) AS schedule_id,
       CAST(EXISTS (SELECT 1 FROM live_channel_streams s JOIN live_sources src ON src.id = s.source_id
                    WHERE s.channel_id = c.id AND s.missing_since IS NULL AND src.preload_enabled = 1)
            AS INTEGER) AS switched,
       CAST(coalesce((SELECT s.source_id FROM live_channel_streams s
                      WHERE s.channel_id = c.id AND s.missing_since IS NULL
                      ORDER BY s.rank, s.id LIMIT 1), 0) AS INTEGER) AS first_source_id
FROM live_channels c CROSS JOIN live_config cfg
WHERE cfg.id = 1 AND c.enabled = 1 AND c.missing_since IS NULL AND c.deleted_at IS NULL
  AND coalesce(c.strategy, cfg.default_strategy) <> 'on_demand'
ORDER BY coalesce(c.number, 2147483647), c.id;

-- name: ListLiveReceptionWindows :many
-- Every window of every schedule with the name and the time zone of its schedule.
SELECT w.schedule_id, s.name, s.tz, w.weekdays, w.start_minute, w.end_minute
FROM live_reception_windows w JOIN live_reception_schedules s ON s.id = w.schedule_id
ORDER BY w.schedule_id, w.start_minute, w.id;

-- name: ListLiveReceptionSchedules :many
-- The names of the schedules (LiveIngest.scheduleName), also of those without a window.
SELECT id, name, tz FROM live_reception_schedules ORDER BY id;

-- name: ListLiveChannelUseDays :many
-- The use of the channels for "automatisch" (04 6.2): per channel the days (UTC) since since on
-- which it was shown at least min_ms in live sessions (over all profiles), and when it was shown
-- last. A tune still open counts up to now.
SELECT d.channel_id, CAST(count(*) AS INTEGER) AS days, CAST(max(d.last_shown) AS INTEGER) AS last_shown
FROM (
    SELECT t.channel_id, t.shown_at / 86400000 AS day, max(t.shown_at) AS last_shown
    FROM live_session_tunes t JOIN live_sessions ls ON ls.id = t.session_id
    WHERE t.shown_at >= @since AND ls.kind = 'live'
    GROUP BY t.channel_id, day
    HAVING sum(coalesce(t.ended_at, CAST(@now AS INTEGER)) - t.shown_at) >= CAST(@min_ms AS INTEGER)
) AS d
GROUP BY d.channel_id;

-- name: ListLiveWatchingFavorites :many
-- The favourites of the profiles that watch live TV now (an open live session), each channel once,
-- in the order of the favourites (04 6.2 rule 1).
SELECT f.channel_id, CAST(min(f.position) AS INTEGER) AS position
FROM live_favorites f
WHERE f.profile_id IN (SELECT ls.profile_id FROM live_sessions ls WHERE ls.ended_at IS NULL AND ls.kind = 'live')
GROUP BY f.channel_id
ORDER BY position, f.channel_id;

-- name: ListLivePreloadSources :many
-- The sources whose switch "Vorladen fuer Sender dieser Quelle" is on (Entry.PreloadEnabled).
SELECT id FROM live_sources WHERE preload_enabled = 1;

-- name: GetLiveChannelStrategy :one
-- The strategy in force of one channel: its own, or the default (Channel.Strategy).
SELECT CAST(coalesce(c.strategy, cfg.default_strategy) AS TEXT) AS strategy,
       CAST(CASE WHEN c.strategy IS NULL THEN coalesce(cfg.default_schedule_id, 0)
                 ELSE coalesce(c.schedule_id, 0) END AS INTEGER) AS schedule_id
FROM live_channels c CROSS JOIN live_config cfg
WHERE c.id = ? AND cfg.id = 1;
