-- The programmes a reminder looks at in epg.db (package store/epgq, concept 28 stage 2, 09 6.3,
-- 10; owner: package live/epg, reminders.go, for package live/reminder). Times are Unix
-- milliseconds in the time of the source (without the shift of a mapping, which package live/epg
-- adds).

-- name: RemProgrammes :many
-- The programmes of one EPG channel that begin in the search window of 09 6.3, with the raw
-- features of the programme reference (07 3.10).
SELECT p.start_utc, p.stop_utc, p.title_norm, t.text AS title, s.text AS subtitle, p.episode_ns,
       p.episode_onscreen, p.ext_prog_id
FROM epg_programmes p
JOIN epg_titles t ON t.id = p.title_id
LEFT JOIN epg_titles s ON s.id = p.subtitle_id
WHERE p.epg_channel_id = @epg_channel_id AND p.start_utc >= @from_utc AND p.start_utc <= @to_utc
ORDER BY p.start_utc, p.id;
