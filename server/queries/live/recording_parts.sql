-- The parts and gaps of live recordings as their writers keep them (package store/liveq, concept
-- 28 stage 5, 07-datenmodell.md 3.9, 11-dvr.md 5; owner: package live/dvr, the writer P4). Times
-- are Unix milliseconds. Every statement stands alone, outside any transaction that waits for
-- something else (07 8.1): the writer saves its stand after fdatasync. The writer moves a recording
-- only between waiting, recording and recording_gap; the start and the end are the planner's.

-- name: DvwNextPart :one
SELECT CAST(coalesce(max(seq), 0) + 1 AS INTEGER) AS seq FROM live_recording_parts WHERE recording_id = @recording_id;

-- name: DvwNextGap :one
SELECT CAST(coalesce(max(seq), 0) + 1 AS INTEGER) AS seq FROM live_recording_gaps WHERE recording_id = @recording_id;

-- name: DvwInsertPart :exec
INSERT INTO live_recording_parts (recording_id, seq, storage_id, stream_id, started_at, params, state)
VALUES (@recording_id, @seq, @storage_id, sqlc.narg('stream_id'), @started_at, sqlc.narg('params'), 'open');

-- name: DvwSavePart :exec
-- The stand after fdatasync: bytes on the disk, the last time and the data errors so far.
UPDATE live_recording_parts
SET bytes = @bytes, first_pts = coalesce(first_pts, sqlc.narg('first_pts')), last_pts = sqlc.narg('last_pts'),
    data_errors = @data_errors
WHERE recording_id = @recording_id AND seq = @seq AND state IN ('open', 'hung');

-- name: DvwClosePart :exec
UPDATE live_recording_parts
SET state = 'closed', ended_at = @ended_at, bytes = @bytes, first_pts = coalesce(first_pts, sqlc.narg('first_pts')),
    last_pts = sqlc.narg('last_pts'), data_errors = @data_errors
WHERE recording_id = @recording_id AND seq = @seq AND state IN ('open', 'hung');

-- name: DvwHungPart :exec
-- A write call on the part has not returned (11 5.4); it is closed once it does.
UPDATE live_recording_parts SET state = 'hung' WHERE recording_id = @recording_id AND seq = @seq AND state = 'open';

-- name: DvwMissingPart :exec
-- The file of the part is gone (10.6); the recording keeps its other parts and says so.
UPDATE live_recording_parts SET state = 'missing', bytes = 0 WHERE recording_id = @recording_id AND seq = @seq;

-- name: DvwFilesMissing :exec
UPDATE live_recordings SET files_missing = 1 WHERE id = @id;

-- name: DvwRecordingBytes :exec
-- The size of a recording is the sum of the saved stands of its parts.
UPDATE live_recordings
SET bytes = (SELECT CAST(coalesce(sum(bytes), 0) AS INTEGER) FROM live_recording_parts WHERE recording_id = @id)
WHERE id = @id;

-- name: DvwWriting :exec
-- Data is written again: the first keyframe of a waiting recording, or the end of a gap.
UPDATE live_recordings
SET state = 'recording', started_at = coalesce(started_at, @now), updated_at = @now
WHERE id = @id AND state IN ('waiting', 'recording_gap');

-- name: DvwInGap :exec
UPDATE live_recordings SET state = 'recording_gap', updated_at = @now WHERE id = @id AND state = 'recording';

-- name: DvwOpenGap :exec
INSERT INTO live_recording_gaps (recording_id, seq, started_at, reason, after_part)
VALUES (@recording_id, @seq, @started_at, @reason, sqlc.narg('after_part'));

-- name: DvwCloseGap :exec
UPDATE live_recording_gaps
SET ended_at = max(@ended_at, started_at)
WHERE recording_id = @recording_id AND seq = @seq AND ended_at IS NULL;

-- name: DvwRunningGap :one
-- The gap that runs, if any: the newest without an end.
SELECT * FROM live_recording_gaps
WHERE recording_id = @recording_id AND ended_at IS NULL
ORDER BY seq DESC LIMIT 1;

-- name: DvwParts :many
SELECT * FROM live_recording_parts WHERE recording_id = @recording_id ORDER BY seq;

-- name: DvwOpenParts :many
-- The parts that were being written when the server stopped (recovery at the start, 11 5.7).
SELECT * FROM live_recording_parts WHERE state IN ('open', 'hung') ORDER BY recording_id, seq;

-- name: DvwInterrupted :many
-- The recordings that were running when the server stopped (11 3.7).
SELECT id, state FROM live_recordings WHERE state IN ('waiting', 'recording', 'recording_gap') ORDER BY id;

-- name: DvwRecordingState :one
SELECT state FROM live_recordings WHERE id = @id;
