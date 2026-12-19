-- The storage of the TV recordings (concept 32 package 2, sections 6.1, 6.2 and 8.1; package
-- recording only, store/recordingq): the settings recording.*, the folder key and the own quota of
-- an account. Times are Unix milliseconds. No query touches items, media_files or tracks
-- (CLAUDE.md rule 2).

-- name: ListRecordingSettings :many
SELECT key, value FROM settings WHERE key LIKE 'recording.%';

-- name: SetRecordingSetting :exec
INSERT INTO settings (key, value, updated_at) VALUES (@key, @value, @now)
ON CONFLICT (key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at;

-- name: ListRecordingAccounts :many
-- Every account with its own quota (NULL: the default), by e-mail address.
SELECT id, email, recording_quota_gb FROM accounts ORDER BY email, id;

-- name: GetRecordingAccount :one
SELECT id, email, recording_quota_gb, recording_key FROM accounts WHERE id = @id;

-- name: SetRecordingQuota :execrows
-- An own quota of the account, or NULL for the default.
UPDATE accounts SET recording_quota_gb = sqlc.narg('quota_gb'), updated_at = @now WHERE id = @id;

-- name: SetRecordingKey :execrows
-- Stores the folder key of an account only while it has none: two callers that draw a key at the
-- same moment keep the first one.
UPDATE accounts SET recording_key = @recording_key WHERE id = @id AND recording_key IS NULL;
