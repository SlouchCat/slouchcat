-- The statistics of the TV recordings (concept 32 package 8, section 16; package recording only,
-- store/recordingq). The administration reads them through recording.Service.Stats. Every query is
-- a sum or a count without a title and without a profile; the accounts of the stock come from
-- ListRecordingAccounts and ListRecordingUsage. Times are Unix milliseconds in UTC, a period is
-- [from_ms, to_ms). No query touches items, media_files or tracks (CLAUDE.md rule 2).

-- name: RecordingStatsStock :one
-- The stock (section 16.3, "Aufnahmen insgesamt" and "Speicherverbrauch"): the recordings with data
-- on the disk of the store set now, running ones included; not failed ones, not those whose file is
-- missing, not those being deleted, no cancelled marker. running: those of them that run now (V-5 of
-- section 13.4).
SELECT COUNT(*) AS recordings, CAST(COALESCE(SUM(bytes), 0) AS INTEGER) AS bytes,
       CAST(COALESCE(SUM(state = 'recording'), 0) AS INTEGER) AS running
FROM recordings
WHERE store_id = @store_id
  AND state IN ('recording', 'completed', 'incomplete', 'cancelled')
  AND cancelled_marker = 0 AND file_missing = 0 AND deleting = 0;

-- name: RecordingStatsEnded :many
-- The rows of the history that ended in the period, per end (millisecond) and outcome: how many,
-- their recorded duration and how many of those with data were watched (section 16.3: over every
-- profile together at least two minutes or half the duration, whichever is less; played time up to
-- today, a deleted recording with its value at the deletion). The exact end gives the calendar day in
-- any zone, also one whose offset is no whole number of quarter hours. A row without an outcome
-- (running) has no end and does not count.
SELECT CAST(ended_at AS INTEGER) AS ended_at, outcome,
       COUNT(*) AS total,
       CAST(COALESCE(SUM(duration_ms), 0) AS INTEGER) AS duration_ms,
       CAST(COALESCE(SUM(CASE WHEN outcome <> 'failed' AND played_ms > 0
                               AND (played_ms >= 120000 OR played_ms * 2 >= duration_ms) THEN 1 ELSE 0 END), 0) AS INTEGER) AS watched
FROM recording_history
WHERE ended_at >= @from_ms AND ended_at < @to_ms AND outcome IS NOT NULL
GROUP BY 1, 2
ORDER BY 1, 2;

-- name: RecordingStatsChannels :many
-- The channels with the most recordings with data that ended in the period (section 16.3), at most
-- limit_count. A channel counts by its id with the name of its newest row; a deleted channel (id
-- emptied) by its copied name. A tie is ordered by name, then id.
SELECT channel_id, channel_name, MAX(ended_at) AS last_ended, COUNT(*) AS total
FROM recording_history
WHERE ended_at >= @from_ms AND ended_at < @to_ms AND outcome IN ('completed', 'incomplete', 'cancelled')
GROUP BY channel_id, CASE WHEN channel_id IS NULL THEN channel_name END
ORDER BY total DESC, channel_name, channel_id
LIMIT @limit_count;

-- name: RecordingStatsPlayed :one
-- The played time of the recordings in the period (section 16.3, "Wiedergabezeit", from the quarter
-- hours of 11.5): the quarter hours that begin in it, over every profile.
SELECT CAST(COALESCE(SUM(played_ms), 0) AS INTEGER) AS played_ms
FROM recording_watch_time
WHERE quarter >= @from_quarter AND quarter < @to_quarter;

-- name: RecordingStatsActiveAccounts :one
-- The accounts with a recording that ended in the period or with played time of a recording in a
-- quarter hour that begins in it (section 16.3, "Aktive Konten"): a number.
SELECT COUNT(*) FROM (
    SELECT account_id FROM recording_history
    WHERE ended_at >= @from_ms AND ended_at < @to_ms AND outcome IS NOT NULL
    UNION
    SELECT p.account_id FROM recording_watch_time AS w JOIN profiles AS p ON p.id = w.profile_id
    WHERE w.quarter >= @from_quarter AND w.quarter < @to_quarter
);
