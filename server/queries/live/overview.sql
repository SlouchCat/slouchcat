-- The overview of the live administration (LA-01, getLiveOverview) and what the running streams
-- write back (04 T-22): the state of a source entry only when it changes, its parameters at most
-- once per run.

-- name: CountLiveChannelsOverview :one
-- Channels without the tombstones of deleted ones; active = enabled.
SELECT count(*) AS channels, CAST(coalesce(sum(enabled), 0) AS INTEGER) AS active
FROM live_channels
WHERE deleted_at IS NULL;

-- name: CountLiveAccountsEnabled :one
-- Accounts with the switch Live-TV on (setup.accountsEnabled).
SELECT count(*) FROM accounts WHERE can_live_tv = 1;

-- name: SetLiveChannelStreamHealth :execrows
-- The state of a source entry after a run (T-22): written only when state or code change; ok
-- also stamps last_ok_at. A state of the import (drm, local_not_allowed ...) is never
-- overwritten: such entries are not connected.
UPDATE live_channel_streams
SET state = @state,
    state_since = CASE WHEN state <> @state THEN @now ELSE state_since END,
    last_error = sqlc.narg('last_error'),
    last_ok_at = CASE WHEN @state = 'ok' THEN @now ELSE last_ok_at END,
    updated_at = @now
WHERE id = @id
  AND state IN ('unknown', 'ok', 'failing')
  AND (state <> @state OR coalesce(last_error, '') <> coalesce(sqlc.narg('last_error'), ''));

-- name: MergeLiveChannelStreamParams :execrows
-- The measured parameters of a source entry (segmentSeconds, maxGopSeconds, bitrateKbps and the
-- technique of LA-06), merged into the stored ones: a run that measured no value keeps it.
UPDATE live_channel_streams
SET params = json_patch(coalesce(params, '{}'), @params),
    params_at = @now
WHERE id = @id;

-- name: CountLiveRecordingsOverview :one
-- The recordings of all profiles as numbers only (LA-01, LA-20, contract 1.52.0): running = waiting
-- for the stream or writing, scheduled = appointments whose writing begins before @until (the
-- next 24 hours, 15 LA-01). No title, account or channel.
SELECT CAST(ifnull(sum(state IN ('waiting', 'recording', 'recording_gap')), 0) AS INTEGER) AS running,
       CAST(ifnull(sum(state = 'scheduled' AND core_start - pre_minutes * 60000 < @until), 0) AS INTEGER) AS scheduled
FROM live_recordings
WHERE state IN ('scheduled', 'waiting', 'recording', 'recording_gap');
