-- Storage locations of live TV (package store/liveq, concept 28 stage 4, 07-datenmodell.md 3.1
-- live_storage, 10-timeshift.md 10; owner: package live/storage). Stage 4 writes only the role
-- timeshift, which has at most one row. A move to another folder replaces the row under a higher
-- id: running buffers keep the old id, and another id is another location. Times are Unix
-- milliseconds.

-- name: GetLiveStorageActive :one
SELECT * FROM live_storage WHERE role = @role AND status = 'active';

-- name: NextLiveStorageID :one
-- Read before the old row goes, so the new id differs from it and from every earlier location.
SELECT CAST(coalesce(max(id), 0) + 1 AS INTEGER) AS id
FROM (SELECT id FROM live_storage UNION ALL SELECT id FROM live_storage_cleanup);

-- name: DeleteLiveStorageActive :exec
DELETE FROM live_storage WHERE role = @role AND status = 'active';

-- name: InsertLiveStorage :one
INSERT INTO live_storage (id, role, status, path, marker_id, fs_type, device_no, reserve_bytes, reserve_pct,
                          cap_bytes, health, health_since, checked_at, created_at)
VALUES (@id, @role, 'active', @path, @marker_id, @fs_type, sqlc.narg('device_no'), @reserve_bytes,
        sqlc.narg('reserve_pct'), sqlc.narg('cap_bytes'), @health, @health_since, @checked_at, @created_at)
RETURNING *;

-- name: UpdateLiveStorageCheck :exec
-- The device number follows a remount of the same folder (same marker and file system type).
UPDATE live_storage
SET device_no = sqlc.narg('device_no'), health = @health, health_since = @health_since, checked_at = @checked_at
WHERE id = @id;

-- name: UpdateLiveStorageReserve :exec
-- The reserve the administrator set (LTV-019.13, 15 LA-16): the larger of reserve_bytes and
-- reserve_pct of the volume stays free.
UPDATE live_storage
SET reserve_bytes = @reserve_bytes, reserve_pct = sqlc.narg('reserve_pct')
WHERE id = @id;

-- name: KeepLiveStorageForCleanup :exec
-- Before the row of timeshift goes: its folder is cleaned up later, unless it is the new location.
INSERT INTO live_storage_cleanup (id, path, marker_id, fs_type, device_no, left_at)
SELECT s.id, s.path, s.marker_id, s.fs_type, s.device_no, @left_at
FROM live_storage AS s
WHERE s.role = 'timeshift' AND s.status = 'active' AND NOT (s.path = @path AND s.marker_id = @marker_id);

-- name: DeleteLiveStorageCleanupOf :exec
-- An earlier location is in use again: the sweep of the location in use covers it.
DELETE FROM live_storage_cleanup WHERE path = @path AND marker_id = @marker_id;

-- name: ListLiveStorageCleanup :many
SELECT * FROM live_storage_cleanup ORDER BY id;

-- name: DeleteLiveStorageCleanup :exec
DELETE FROM live_storage_cleanup WHERE id = @id;

-- The location "Aufnahmen" (stage 5, 11 10, E-28-51 (A)). There is no row until the administrator
-- chooses a folder (interpretation Z-3). A move sets the row in use read_only: its recordings play
-- and are deleted there, a running one writes its parts there to the end, and the row goes once no
-- part points to it any more (parts reference live_storage without cascade).

-- name: ListLiveStorageReadOnly :many
SELECT * FROM live_storage WHERE role = @role AND status = 'read_only' ORDER BY id;

-- name: ListLiveStorageRolePaths :many
-- The folders of every location of a role, active and read_only (the hook of package library,
-- AK-L-148).
SELECT path FROM live_storage WHERE role = @role ORDER BY id;

-- name: SetLiveStorageReadOnly :exec
UPDATE live_storage SET status = 'read_only' WHERE role = @role AND status = 'active';

-- name: ReactivateLiveStorage :one
-- A read_only location becomes the one in use again: same folder, same marker, its parts stay.
UPDATE live_storage
SET status = 'active', fs_type = @fs_type, device_no = sqlc.narg('device_no'), reserve_bytes = @reserve_bytes,
    reserve_pct = sqlc.narg('reserve_pct'), cap_bytes = sqlc.narg('cap_bytes'), health = @health,
    health_since = @health_since, checked_at = @checked_at
WHERE id = @id AND status = 'read_only'
RETURNING *;

-- name: ListLiveStorageAtPath :many
SELECT * FROM live_storage WHERE role = @role AND path = @path ORDER BY id;

-- name: MoveLiveRecordingPartsToStorage :exec
-- A folder set up again under a new marker (renewal) is the same folder: its parts go along.
UPDATE live_recording_parts SET storage_id = @to_id WHERE storage_id = @from_id;

-- name: DeleteLiveStorageReadOnlyEmpty :execrows
DELETE FROM live_storage
WHERE id = @id AND status = 'read_only'
  AND NOT EXISTS (SELECT 1 FROM live_recording_parts AS p WHERE p.storage_id = @id);

-- name: UpdateLiveStorageCap :exec
-- The limit "insgesamt hoechstens" of a location "Aufnahmen" (11 8.3); NULL is none.
UPDATE live_storage SET cap_bytes = sqlc.narg('cap_bytes') WHERE id = @id;

-- name: SumLiveRecordingPartBytesAt :one
-- The secured bytes of the parts on a location (11 8.3, LA-16 usedBytes).
SELECT CAST(coalesce(sum(bytes), 0) AS INTEGER) AS bytes FROM live_recording_parts WHERE storage_id = @storage_id;

-- name: ListLiveRecordingIDs :many
-- Every recording with a row, also one being deleted: its folder is never an orphan (11 10.7).
SELECT id FROM live_recordings;

-- name: LiveRecordingExists :one
-- Asked again right before the files of an orphan folder go (review N-1).
SELECT EXISTS (SELECT 1 FROM live_recordings WHERE id = @id) AS found;
