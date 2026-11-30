-- The named reception schedules (package store/liveq, concept 28, 07-datenmodell.md 3.4; 15 LA-09
-- "Zeitplaene"; owner: package live/catalog, listLiveSchedules, createLiveSchedule,
-- updateLiveSchedule, deleteLiveSchedule). Weekdays are bits (bit 0 = Monday), start and end the
-- minute of the day in the zone of the schedule; an end before the start ends on the next day.

-- name: ListLiveSchedules :many
-- Every schedule by name with the number of the channels on it (tombstones do not count).
SELECT s.id, s.name, s.tz,
       CAST((SELECT count(*) FROM live_channels c WHERE c.schedule_id = s.id AND c.deleted_at IS NULL) AS INTEGER) AS channels
FROM live_reception_schedules s
ORDER BY s.name COLLATE NOCASE, s.id;

-- name: GetLiveSchedule :one
SELECT s.id, s.name, s.tz,
       CAST((SELECT count(*) FROM live_channels c WHERE c.schedule_id = s.id AND c.deleted_at IS NULL) AS INTEGER) AS channels
FROM live_reception_schedules s
WHERE s.id = ?;

-- name: ListLiveScheduleWindows :many
SELECT id, schedule_id, weekdays, start_minute, end_minute FROM live_reception_windows ORDER BY schedule_id, id;

-- name: ListLiveScheduleWindowsOf :many
SELECT id, schedule_id, weekdays, start_minute, end_minute FROM live_reception_windows WHERE schedule_id = ? ORDER BY id;

-- name: LiveScheduleNameTaken :one
-- A name of another schedule, without regard to case (LA-09: two schedules "Abends" and "abends"
-- are one name to the administrator).
SELECT EXISTS (SELECT 1 FROM live_reception_schedules WHERE lower(name) = lower(@name) AND id <> @id) AS taken;

-- name: InsertLiveSchedule :one
INSERT INTO live_reception_schedules (name, tz, created_at, updated_at) VALUES (@name, @tz, @now, @now)
RETURNING id;

-- name: UpdateLiveSchedule :execrows
UPDATE live_reception_schedules SET name = @name, tz = @tz, updated_at = @now WHERE id = @id;

-- name: DeleteLiveScheduleWindows :exec
DELETE FROM live_reception_windows WHERE schedule_id = ?;

-- name: InsertLiveScheduleWindow :exec
INSERT INTO live_reception_windows (schedule_id, weekdays, start_minute, end_minute)
VALUES (@schedule_id, @weekdays, @start_minute, @end_minute);

-- name: ResetLiveScheduleChannels :many
-- The channels of a deleted schedule fall back to "Standard" in the transaction of the delete
-- (07 3.4); the foreign key has no action, so the delete fails without this step.
UPDATE live_channels SET strategy = NULL, schedule_id = NULL, updated_at = @now WHERE schedule_id = @schedule_id
RETURNING id, deleted_at;

-- name: DeleteLiveSchedule :execrows
-- The windows go along (ON DELETE CASCADE).
DELETE FROM live_reception_schedules WHERE id = ?;
