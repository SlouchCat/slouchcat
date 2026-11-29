-- The watch time of live TV (package store/liveq, concept 28, 03 DR-12, 04 T-21 and 10.3, 07 3.6;
-- owner: package live, live.Sessions). It counts what the server delivered: every distinct segment
-- of a session with its duration, per profile and quarter hour (quarter = server milliseconds /
-- 900000), never a channel. The daily limit and the report of package playback and the statistics
-- of package admin read it through package live (T-26: they may not import liveq).

-- name: AddLiveWatchTime :exec
-- Adds watched time to one quarter hour of a profile; a quarter never holds more than 15 minutes.
INSERT INTO live_watch_time (profile_id, quarter, played_ms)
VALUES (@profile_id, @quarter, min(900000, CAST(@played_ms AS INTEGER)))
ON CONFLICT (profile_id, quarter) DO UPDATE SET
    played_ms = min(900000, live_watch_time.played_ms + excluded.played_ms);

-- name: SumLiveWatchMs :one
-- Watched time of a profile in the quarter hours of [from, to).
SELECT CAST(coalesce(SUM(played_ms), 0) AS INTEGER) AS played_ms
FROM live_watch_time
WHERE profile_id = @profile_id AND quarter * 900000 >= @from_ms AND quarter * 900000 < @to_ms;

-- name: LiveWatchByQuarter :many
-- Watched time of a profile per quarter hour of [from, to), oldest first.
SELECT quarter, played_ms
FROM live_watch_time
WHERE profile_id = @profile_id AND quarter * 900000 >= @from_ms AND quarter * 900000 < @to_ms
ORDER BY quarter;

-- name: StatsLiveWatchByProfile :many
-- Watched time and live sessions per profile with its account in [from, to), most first (the
-- statistics of the administration, without a channel).
WITH watched AS (
    SELECT profile_id, SUM(played_ms) AS watched_ms
    FROM live_watch_time
    WHERE quarter * 900000 >= @from_ms AND quarter * 900000 < @to_ms
    GROUP BY profile_id
)
SELECT p.id AS profile_id, p.name AS profile_name, a.email AS account_email,
       CAST(w.watched_ms AS INTEGER) AS watched_ms,
       CAST((SELECT count(*) FROM live_sessions s
             WHERE s.profile_id = p.id AND s.started_at >= @from_ms AND s.started_at < @to_ms) AS INTEGER) AS plays
FROM watched AS w
JOIN profiles AS p ON p.id = w.profile_id
JOIN accounts AS a ON a.id = p.account_id
ORDER BY w.watched_ms DESC, p.id;

-- name: StatsLiveWatchByQuarter :many
-- Watched time of every profile per quarter hour of [from, to) (the watch-time grid).
SELECT quarter, CAST(SUM(played_ms) AS INTEGER) AS watched_ms
FROM live_watch_time
WHERE quarter * 900000 >= @from_ms AND quarter * 900000 < @to_ms
GROUP BY quarter
ORDER BY quarter;
