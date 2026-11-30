-- The programme guide of the viewers in slouchcat.db (package store/liveq, concept 28 stage 2,
-- 09 8; owner: packages live and live/epg, the guide of the viewers). Like viewer.sql, every query
-- that reads channels reads the view live_visible_channels, never the table
-- (TestLiveViewerQueriesUseVisibleChannels). The programmes themselves are in epg.db (queries/epg);
-- Go joins both files (09 8, E-28-24 (a)).

-- name: GuideListChannelEPG :many
-- The mapping of every visible channel with programme data: a mapping auto or manual whose EPG
-- channel was in the last import (not orphaned), of a source that is switched on (09 5).
SELECT m.channel_id, m.source_id, m.xmltv_id, m.shift_minutes, s.every_minutes, s.last_success_at
FROM live_channel_epg m
JOIN live_visible_channels c ON c.id = m.channel_id
JOIN live_epg_sources s ON s.id = m.source_id
WHERE m.mode IN ('auto', 'manual') AND m.orphaned_since IS NULL AND s.enabled = 1
ORDER BY m.channel_id;

-- name: GuideGetChannelEPG :one
-- The mapping of one visible channel with programme data, as GuideListChannelEPG.
SELECT m.channel_id, m.source_id, m.xmltv_id, m.shift_minutes, s.every_minutes, s.last_success_at
FROM live_channel_epg m
JOIN live_visible_channels c ON c.id = m.channel_id
JOIN live_epg_sources s ON s.id = m.source_id
WHERE m.channel_id = @channel_id AND m.mode IN ('auto', 'manual') AND m.orphaned_since IS NULL AND s.enabled = 1;

-- name: GuideOpenReminderID :one
-- The open reminder of the profile for one programme (LiveProgramme.mine, RD-20): the programme
-- reference stores the start as the guide shows it (with the shift of the mapping).
SELECT r.id
FROM live_reminders r
JOIN live_visible_channels c ON c.id = r.channel_id
WHERE r.profile_id = @profile_id AND r.channel_id = @channel_id AND r.prog_start_utc = @start_utc
  AND r.prog_title_norm = @title_norm AND r.state = 'planned';
