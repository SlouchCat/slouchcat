-- Deleting TV recordings, the comparison with the folder and the history (concept 32 package 4c,
-- sections 6.6, 9.4 and 16; package recording only, store/recordingq). Times are Unix milliseconds
-- in UTC. No query touches items, media_files or tracks (CLAUDE.md rule 2). Plain ASCII.

-- name: InsertRecordingDeletion :exec
-- The place of a recording or of the folder of a deleted account on the delete list (K32-T-18): the
-- store id and the whole path relative to the recording folder. A place listed already stays once.
INSERT INTO recording_deletions (kind, store_id, rel_path, sandbox_origin, created_at)
VALUES (@kind, @store_id, @rel_path, @sandbox_origin, @now)
ON CONFLICT (store_id, rel_path) DO NOTHING;

-- name: MarkRecordingDeleting :execrows
-- Step 1 of a delete (K32-T-18): a recording of the running mode with an end state is marked "wird
-- geloescht"; from now on visible_recordings and the quota leave it out.
UPDATE recordings SET deleting = 1, updated_at = @now
WHERE id = @id AND sandbox_origin = @sandbox_origin AND deleting = 0 AND cancelled_marker = 0
  AND state IN ('completed', 'incomplete', 'failed', 'cancelled');

-- name: DeleteRecordingWithoutFiles :execrows
-- A recording of the running mode with an end state that was never written into a store has nothing
-- on disk: its row goes at once.
DELETE FROM recordings
WHERE id = @id AND sandbox_origin = @sandbox_origin AND deleting = 0 AND cancelled_marker = 0 AND store_id IS NULL
  AND state IN ('completed', 'incomplete', 'failed', 'cancelled');

-- name: ListRecordingDeletions :many
-- The entries of the running mode in the store given: the recordings first, then the folders of
-- deleted accounts.
SELECT * FROM recording_deletions
WHERE sandbox_origin = @sandbox_origin AND store_id = @store_id
ORDER BY CASE kind WHEN 'recording' THEN 0 ELSE 1 END, id;

-- name: CountRecordingDeletionsBelow :one
-- How many recordings below the folder of an account (prefix: accounts/<key>/) are still on the list.
SELECT COUNT(*) FROM recording_deletions
WHERE kind = 'recording' AND store_id = @store_id AND substr(rel_path, 1, length(CAST(@prefix AS TEXT))) = CAST(@prefix AS TEXT);

-- name: DeleteDeletedRecording :execrows
-- The last step of a delete: the row of the recording that is being deleted goes.
DELETE FROM recordings WHERE public_id = @public_id AND store_id = @store_id AND deleting = 1;

-- name: ForgetDeletingRecordings :execrows
-- The folder changes to another store (W-5): the rows of the running mode that are being deleted in
-- an earlier store go, in the transaction of the change. Their entries stay on the delete list and
-- are worked off when that store is set again (DeleteDeletedRecording then finds no row).
DELETE FROM recordings
WHERE sandbox_origin = @sandbox_origin AND deleting = 1 AND store_id IS NOT NULL AND store_id <> @store_id;

-- name: DeleteRecordingDeletion :execrows
DELETE FROM recording_deletions WHERE id = @id;

-- name: ListAccountRecordingPlaces :many
-- The recordings of an account that were written into a store, of either origin: what the deletion
-- of the account puts on the list (section 9.4).
SELECT public_id, store_id, sandbox_origin FROM recordings
WHERE account_id = @account_id AND store_id IS NOT NULL;

-- name: ListStoredRecordings :many
-- What the comparison looks at (K32-T-19): the recordings of the running mode in the store given that
-- are not running and not being deleted, with the folder key of their account and the time of their
-- last change (SetRecordingFile changes only a row that is as it was read).
SELECT r.id, r.public_id, r.bytes, r.file_missing, r.rel_path, r.updated_at, a.recording_key FROM recordings AS r
JOIN accounts AS a ON a.id = r.account_id
WHERE r.store_id = @store_id AND r.sandbox_origin = @sandbox_origin AND r.deleting = 0 AND r.cancelled_marker = 0
  AND r.state IN ('completed', 'incomplete', 'failed', 'cancelled');

-- name: ListKnownRecordingFolders :many
-- Every folder of the store the database knows, of either origin and in any state: its account key
-- and its recording key. A folder of these is never unknown.
SELECT a.recording_key, r.public_id FROM recordings AS r
JOIN accounts AS a ON a.id = r.account_id
WHERE r.store_id = @store_id AND a.recording_key IS NOT NULL;

-- name: SetRecordingFile :execrows
-- The comparison sets or clears "Datei fehlt" and follows the size on disk. Only a row of the running
-- mode with an end state that is not being deleted, and only while it is as the comparison read it
-- before it looked at the folder (W-3): a row that changed since (it ended, it was deleted) stays.
UPDATE recordings SET file_missing = @file_missing, bytes = @bytes, updated_at = @now
WHERE id = @id AND sandbox_origin = @sandbox_origin AND deleting = 0
  AND state IN ('completed', 'incomplete', 'failed', 'cancelled')
  AND updated_at = @seen_at AND file_missing = @seen_missing AND bytes = @seen_bytes
  AND (file_missing <> @file_missing OR bytes <> @bytes);

-- name: RecordHistory :exec
-- The row of the history of a recording (K32-T-51): created when it begins or fails, then follows its
-- outcome. Never a title, never a profile. A marker "abgesagt" gets none.
INSERT INTO recording_history (account_id, recording_id, channel_id, channel_name, kind, outcome, reason,
                               started_at, ended_at, duration_ms, bytes, created_at, updated_at)
SELECT r.account_id, r.id, r.channel_id, r.channel_name, r.kind,
       CASE WHEN r.state IN ('completed', 'incomplete', 'failed', 'cancelled') THEN r.state END,
       r.reason, r.started_at, r.ended_at, r.duration_ms, r.bytes, @now, @now
FROM recordings AS r
WHERE r.id = @id AND r.cancelled_marker = 0 AND r.state IN ('recording', 'completed', 'incomplete', 'failed', 'cancelled')
ON CONFLICT (recording_id) DO UPDATE SET outcome = excluded.outcome, reason = excluded.reason,
    started_at = excluded.started_at, ended_at = excluded.ended_at, duration_ms = excluded.duration_ms,
    bytes = excluded.bytes, updated_at = excluded.updated_at;

-- name: ListUnfinishedHistory :many
-- The rows of the history without an outcome whose recording has an end state: an end whose row of
-- the history was not written (the daily job repairs them with RecordHistory, W-4). Only recordings of
-- the running mode (section 17.2: a row of the other mode copied along stays untouched).
SELECT h.recording_id FROM recording_history AS h
JOIN recordings AS r ON r.id = h.recording_id
WHERE h.outcome IS NULL AND r.cancelled_marker = 0 AND r.sandbox_origin = @sandbox_origin
  AND r.state IN ('completed', 'incomplete', 'failed', 'cancelled');

-- name: DeleteOrphanHistory :execrows
-- A row of the history without an outcome whose recording no longer exists had no end (W-4): it goes,
-- as the trigger recordings_gone_from_history removes it when the recording goes.
DELETE FROM recording_history
WHERE outcome IS NULL AND recording_id IS NOT NULL
  AND NOT EXISTS (SELECT 1 FROM recordings AS r WHERE r.id = recording_history.recording_id);

-- name: ForgetRecordingHistory :exec
-- A recording that ended without data as "Abgebrochen" had no recording activity: its row goes.
DELETE FROM recording_history WHERE recording_id = @recording_id AND outcome IS NULL;

-- name: SetRecordingHistoryDeleted :exec
UPDATE recording_history SET deleted_at = @now, updated_at = @now WHERE recording_id = @recording_id AND deleted_at IS NULL;

-- name: DeleteOldRecordingHistory :execrows
-- The history is kept 400 days after the end of a recording (section 16.4).
DELETE FROM recording_history WHERE ended_at IS NOT NULL AND ended_at < @before;

-- name: GetRecordingNoticeProfile :one
-- The profile whose inbox gets the message about a recording (K32-S-08): the profile that ordered it
-- when it may see it, else the primary profile of the account (0 when there is none).
SELECT CAST(COALESCE((SELECT v.profile_id FROM visible_recordings AS v WHERE v.recording_id = r.id AND v.profile_id = r.profile_id),
                     (SELECT p.id FROM profiles AS p WHERE p.account_id = r.account_id AND p.is_default = 1), 0) AS INTEGER) AS profile_id
FROM recordings AS r WHERE r.id = @id;
