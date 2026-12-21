-- The TV recordings (concept 32 package 3b part 1, sections 7, 8, 9 and 17.2; package recording only,
-- store/recordingq). Times are Unix milliseconds in UTC. No query touches items, media_files or
-- tracks (CLAUDE.md rule 2). The file is plain ASCII: sqlc counts bytes when it rewrites parameters.
--
-- Every query a viewer's answer comes from joins visible_recordings with the profile of the session
-- and carries the account of the session (K32-S-05, K32-S-06, K32-S-09) and the rule "Nur im
-- Heimnetz" (section 9.5): away from home (away = 1) a recording is hidden when its remembered value
-- says so or its channel is one of hidden_channels, the channels whose source carries the switch
-- today (a JSON array). The test in package recording checks that for every such query.
-- The queries of the planner and of the administration read without a profile; the administration
-- gets no title (section 9.2, O-13).

-- name: InsertRecording :one
INSERT INTO recordings (public_id, account_id, profile_id, rule_id, kind, sandbox_origin, channel_id, channel_name, channel_number,
                        home_only, epg_source_id, epg_channel_id, programme_start, programme_end, title, subtitle, description, season, episode,
                        episode_id, series_id, categories, year, series_key, air_start, air_end, window_start, window_end,
                        state, reason, created_at, updated_at)
VALUES (@public_id, @account_id, @profile_id, @rule_id, @kind, @sandbox_origin, @channel_id, @channel_name, @channel_number,
        @home_only, @epg_source_id, @epg_channel_id, @programme_start, @programme_end, @title, @subtitle, @description, @season, @episode,
        @episode_id, @series_id, @categories, @year, @series_key, @air_start, @air_end, @window_start, @window_end,
        @state, @reason, @now, @now)
RETURNING id;

-- name: GetRecording :one
-- One recording by its row id, for the planner.
SELECT * FROM recordings WHERE id = @id;

-- name: FindProgrammeRecording :one
-- The recording of the account and of the origin given for a programme (channel and programme start)
-- that is planned, waits or runs (K32-T-30, per origin, section 17.2). Only its public id and the
-- remembered switch "Nur im Heimnetz": what a profile gets of it comes through GetVisibleRecording.
SELECT public_id, home_only FROM recordings
WHERE account_id = @account_id AND sandbox_origin = @sandbox_origin AND channel_id = @channel_id
  AND programme_start = @programme_start AND state IN ('planned', 'waiting', 'recording');

-- name: FindInstantRecording :one
-- The instant recording without a programme of the account and of the origin given on the channel
-- that waits or runs (K32-T-30). Only its public id and "Nur im Heimnetz", as above.
SELECT public_id, home_only FROM recordings
WHERE account_id = @account_id AND sandbox_origin = @sandbox_origin AND channel_id = @channel_id
  AND programme_start IS NULL AND state IN ('waiting', 'recording');

-- name: CountPlannedRecordings :one
-- The planned recordings of an account (the protection limit of K32-S-15).
SELECT COUNT(*) FROM recordings WHERE account_id = @account_id AND state = 'planned';

-- name: GetVisibleRecording :one
SELECT sqlc.embed(r) FROM recordings AS r
JOIN visible_recordings AS v ON v.recording_id = r.id AND v.profile_id = @profile_id
WHERE r.public_id = @public_id AND r.account_id = @account_id
  AND (CAST(@away AS INTEGER) = 0 OR (r.home_only = 0 AND (r.channel_id IS NULL
       OR r.channel_id NOT IN (SELECT j.value FROM json_each(@hidden_channels) AS j))));

-- name: ListVisibleRecordingsAscending :many
-- The views upcoming (planned, waiting) and running, by the start of the window; the public id breaks
-- a tie, so the cursor names no row number (section 13).
SELECT sqlc.embed(r) FROM recordings AS r
JOIN visible_recordings AS v ON v.recording_id = r.id AND v.profile_id = @profile_id
WHERE r.account_id = @account_id
  AND (CAST(@away AS INTEGER) = 0 OR (r.home_only = 0 AND (r.channel_id IS NULL
       OR r.channel_id NOT IN (SELECT j.value FROM json_each(@hidden_channels) AS j))))
  AND ((CAST(@view AS TEXT) = 'upcoming' AND r.state IN ('planned', 'waiting'))
    OR (CAST(@view AS TEXT) = 'running' AND r.state = 'recording'))
  AND (r.window_start > @after_time OR (r.window_start = @after_time AND r.public_id > @after_public_id))
ORDER BY r.window_start, r.public_id
LIMIT @page;

-- name: CountVisibleRecordings :one
-- How many recordings a view holds for the profile; only what it may see is counted (section 9.3).
SELECT COUNT(*) FROM recordings AS r
JOIN visible_recordings AS v ON v.recording_id = r.id AND v.profile_id = @profile_id
WHERE r.account_id = @account_id
  AND (CAST(@away AS INTEGER) = 0 OR (r.home_only = 0 AND (r.channel_id IS NULL
       OR r.channel_id NOT IN (SELECT j.value FROM json_each(@hidden_channels) AS j))))
  AND ((CAST(@view AS TEXT) = 'upcoming' AND r.state IN ('planned', 'waiting'))
    OR (CAST(@view AS TEXT) = 'running' AND r.state = 'recording')
    OR (CAST(@view AS TEXT) = 'library' AND r.state IN ('completed', 'incomplete', 'failed', 'cancelled')));

-- name: ListVisibleRecordingMarks :many
-- The mark "wird aufgenommen" of the guide: the programmes of the account that are planned, wait or
-- run, as far as the profile may see their recording (section 9.3). With its origin: on a copy a row
-- of the running mode may stand beside the foreign one of the same programme (K32-T-30), and the
-- mark names the one of the running mode. With the profile that ordered it: the mark carries the
-- permission to cancel or stop (canEdit, V-6 of concept 32 section 13.4).
SELECT r.channel_id, r.programme_start, r.public_id, r.state, r.sandbox_origin, r.profile_id FROM recordings AS r
JOIN visible_recordings AS v ON v.recording_id = r.id AND v.profile_id = @profile_id
WHERE r.account_id = @account_id
  AND (CAST(@away AS INTEGER) = 0 OR (r.home_only = 0
       AND r.channel_id NOT IN (SELECT j.value FROM json_each(@hidden_channels) AS j)))
  AND r.channel_id IS NOT NULL AND r.programme_start IS NOT NULL
  AND r.state IN ('planned', 'waiting', 'recording');

-- name: ListActiveRecordings :many
-- What the planner works on: every recording that is planned, waits or runs, by the start of its
-- window (waiting ones of one access get their turn in this order, section 5.3).
SELECT * FROM recordings
WHERE state IN ('planned', 'waiting', 'recording')
ORDER BY window_start, id;

-- name: GetRecordingAccountRight :one
-- The TV right of the account of a recording (K32-T-26, check 2).
SELECT live_tv FROM accounts WHERE id = @id;

-- name: WaitRecording :execrows
-- planned or waiting to waiting with its wait reason (K32-T-24: only when exactly one row is hit).
UPDATE recordings SET state = 'waiting', reason = @reason, updated_at = @now
WHERE id = @id AND state IN ('planned', 'waiting');

-- name: FailRecording :execrows
-- planned or waiting to failed with its reason.
UPDATE recordings SET updated_at = @now, state = 'failed', reason = @reason, ended_at = @now
WHERE id = @id AND state IN ('planned', 'waiting');

-- name: AdmitRecording :execrows
-- planned or waiting to recording, the second half of the admission (K32-T-39). The store is the
-- one the recording is written into.
UPDATE recordings SET updated_at = @now, state = 'recording', reason = NULL, store_id = @store_id,
                      started_at = COALESCE(started_at, @now)
WHERE id = @id AND state IN ('planned', 'waiting');

-- name: FinishRecording :execrows
-- recording to an end state with what the engine measured (K32-T-21).
UPDATE recordings SET updated_at = @now, state = @state, reason = @reason, ended_at = @now, bytes = @bytes,
                      duration_ms = @duration_ms, seams = @seams, missing_ms = @missing_ms,
                      whole_programme = @whole_programme, rel_path = COALESCE(sqlc.narg('rel_path'), rel_path)
WHERE id = @id AND state = 'recording';

-- name: UpdateRecordingProgress :execrows
-- The summary of a running recording, at most every 10 s (K32-T-15): what the writer measured so
-- far and the folder it writes into. Only a row that still runs.
UPDATE recordings SET updated_at = @now, bytes = @bytes, duration_ms = @duration_ms, seams = @seams,
                      missing_ms = @missing_ms, rel_path = COALESCE(sqlc.narg('rel_path'), rel_path)
WHERE id = @id AND state = 'recording';

-- name: CancelForeignRecording :execrows
-- A recording of the other mode that was copied as running, after its window: cancelled with data
-- (section 17.2). Only the row changes; the file is never touched.
UPDATE recordings SET updated_at = @now, state = 'cancelled', reason = 'sandbox', ended_at = @now
WHERE id = @id AND state = 'recording';

-- name: RemoveRecording :execrows
-- "Abgebrochen" without data is no recording: its row goes at once (section 7.1). The state is the
-- one the caller saw, so a row that moved on in between stays.
DELETE FROM recordings WHERE id = @id AND state = @state AND cancelled_marker = 0;

-- name: GetRecordingUsage :one
-- What an account uses of its quota (K32-T-37): the bytes of its recordings in the store set now,
-- running ones included; not those whose file is missing or that are being deleted.
SELECT CAST(COALESCE(SUM(bytes), 0) AS INTEGER) AS used FROM recordings
WHERE account_id = @account_id AND store_id = @store_id AND file_missing = 0 AND deleting = 0;

-- name: ListRecordingUsage :many
-- Per account what it uses (as GetRecordingUsage) and how many recordings it has that run or ended
-- with data.
SELECT account_id,
       CAST(COALESCE(SUM(CASE WHEN store_id = @store_id AND file_missing = 0 AND deleting = 0 THEN bytes ELSE 0 END), 0) AS INTEGER) AS used,
       CAST(COALESCE(SUM(CASE WHEN state IN ('recording', 'completed', 'incomplete', 'cancelled') AND cancelled_marker = 0
                                   AND deleting = 0 THEN 1 ELSE 0 END), 0) AS INTEGER) AS recordings
FROM recordings
GROUP BY account_id;

-- name: CountRunningRecordings :one
-- The recordings of the running mode that run (section 6.7): while there is one, the folder does not
-- change.
SELECT COUNT(*) FROM recordings WHERE sandbox_origin = @sandbox_origin AND state = 'recording';

-- name: CountStoredRecordings :one
-- The recordings of the running mode that were written into a store (section 6.7): while there is
-- one, the folder changes only to a folder with the marker of the same store. A recording being
-- deleted is no longer one (decision of the coordinator on W-5 of the review of package 4c): its
-- files wait on the delete list for their store.
SELECT COUNT(*) FROM recordings WHERE sandbox_origin = @sandbox_origin AND store_id IS NOT NULL AND deleting = 0;

-- name: ListRunningRecordingActivity :many
-- The administration's view (section 9.2, O-13): channel, time, state and account, never a title.
SELECT r.channel_name, r.channel_number, r.account_id, a.email, r.air_start, r.air_end, r.state, r.reason,
       r.sandbox_origin, r.ended_at
FROM recordings AS r JOIN accounts AS a ON a.id = r.account_id
WHERE r.state IN ('waiting', 'recording')
ORDER BY r.window_start, r.id;

-- name: ListPlannedRecordingActivity :many
SELECT r.channel_name, r.channel_number, r.account_id, a.email, r.air_start, r.air_end, r.state, r.reason,
       r.sandbox_origin, r.ended_at
FROM recordings AS r JOIN accounts AS a ON a.id = r.account_id
WHERE r.state = 'planned'
ORDER BY r.window_start, r.id
LIMIT @page;

-- name: ListRecordingProblemActivity :many
-- What ended failed or incomplete since the time given, the newest first.
SELECT r.channel_name, r.channel_number, r.account_id, a.email, r.air_start, r.air_end, r.state, r.reason,
       r.sandbox_origin, r.ended_at
FROM recordings AS r JOIN accounts AS a ON a.id = r.account_id
WHERE r.state IN ('failed', 'incomplete') AND r.ended_at >= @since AND r.deleting = 0
ORDER BY r.ended_at DESC, r.id DESC
LIMIT @page;

-- name: CountHomeOnlyRecordings :one
-- Whether the account has a recording that remembers "Nur im Heimnetz" (1 or 0): only then, or when
-- a source carries the switch today, the place of a request matters at all.
SELECT COUNT(*) FROM (SELECT 1 FROM recordings AS r WHERE r.account_id = @account_id AND r.home_only = 1 LIMIT 1);

-- The groups of the view library (K32-T-55, package 3b part 2): a recording with a series key stands
-- for its series when it is the newest of the series the profile sees; the others stand alone. Only
-- what the profile may see is grouped and counted (section 9.3).

-- name: ListVisibleRecordingGroups :many
SELECT sqlc.embed(r) FROM recordings AS r
JOIN visible_recordings AS v ON v.recording_id = r.id AND v.profile_id = @profile_id
WHERE r.account_id = @account_id
  AND (CAST(@away AS INTEGER) = 0 OR (r.home_only = 0 AND (r.channel_id IS NULL
       OR r.channel_id NOT IN (SELECT j.value FROM json_each(@hidden_channels) AS j))))
  AND r.state IN ('completed', 'incomplete', 'failed', 'cancelled')
  AND (r.series_key IS NULL OR NOT EXISTS (
       SELECT 1 FROM recordings AS y JOIN visible_recordings AS w ON w.recording_id = y.id AND w.profile_id = @profile_id
       WHERE y.account_id = r.account_id AND y.series_key = r.series_key AND y.state IN ('completed', 'incomplete', 'failed', 'cancelled')
         AND (CAST(@away AS INTEGER) = 0 OR (y.home_only = 0 AND (y.channel_id IS NULL
       OR y.channel_id NOT IN (SELECT j.value FROM json_each(@hidden_channels) AS j))))
         AND (y.air_start > r.air_start OR (y.air_start = r.air_start AND y.public_id > r.public_id))))
  AND (r.air_start < @before_time OR (r.air_start = @before_time AND r.public_id < @before_public_id))
ORDER BY r.air_start DESC, r.public_id DESC
LIMIT @page;

-- name: CountVisibleRecordingGroups :one
SELECT COUNT(*) FROM recordings AS r
JOIN visible_recordings AS v ON v.recording_id = r.id AND v.profile_id = @profile_id
WHERE r.account_id = @account_id
  AND (CAST(@away AS INTEGER) = 0 OR (r.home_only = 0 AND (r.channel_id IS NULL
       OR r.channel_id NOT IN (SELECT j.value FROM json_each(@hidden_channels) AS j))))
  AND r.state IN ('completed', 'incomplete', 'failed', 'cancelled')
  AND (r.series_key IS NULL OR NOT EXISTS (
       SELECT 1 FROM recordings AS y JOIN visible_recordings AS w ON w.recording_id = y.id AND w.profile_id = @profile_id
       WHERE y.account_id = r.account_id AND y.series_key = r.series_key AND y.state IN ('completed', 'incomplete', 'failed', 'cancelled')
         AND (CAST(@away AS INTEGER) = 0 OR (y.home_only = 0 AND (y.channel_id IS NULL
       OR y.channel_id NOT IN (SELECT j.value FROM json_each(@hidden_channels) AS j))))
         AND (y.air_start > r.air_start OR (y.air_start = r.air_start AND y.public_id > r.public_id))));

-- name: CountVisibleGroupEpisodes :many
-- How many recordings of each series (keys, a JSON array) the profile sees in the view library, and
-- the newest of them with a match (K32-T-55, package 5a H-6) as "broadcast:row id" ('' without one),
-- both padded to 20 digits so the text compares as the numbers do (a tie of the broadcast goes to the
-- higher row id, as newer in the search decides it): the entry of the group takes its title and its
-- images.
SELECT r.series_key, COUNT(*) AS episodes,
       CAST(COALESCE(MAX(CASE WHEN m.match IN ('auto', 'manual') THEN printf('%020d:%020d', r.air_start, r.id) END), '') AS TEXT) AS matched
FROM recordings AS r
JOIN visible_recordings AS v ON v.recording_id = r.id AND v.profile_id = @profile_id
LEFT JOIN recording_meta AS m ON m.recording_id = r.id
WHERE r.account_id = @account_id
  AND (CAST(@away AS INTEGER) = 0 OR (r.home_only = 0 AND (r.channel_id IS NULL
       OR r.channel_id NOT IN (SELECT j.value FROM json_each(@hidden_channels) AS j))))
  AND r.state IN ('completed', 'incomplete', 'failed', 'cancelled')
  AND r.series_key IN (SELECT k.value FROM json_each(@series_keys) AS k)
GROUP BY r.series_key;

-- name: ListVisibleLibraryRecordings :many
-- The search and the filter by kind of the view library (V-3, V-4 of concept 32 section 13.4): every
-- recording of the view the profile may see, the newest broadcast first, with only what the search
-- and the kind need: the titles of the programme data and of the match (every language, joined by
-- line feeds), no description and no overview. The caller groups them (K32-T-55), matches the search
-- text and filters in Go, so the search runs only inside what the list shows without it (section
-- 9.3) and no text of the request reaches SQL; the rows of the page come through
-- ListVisibleLibraryRecordingsByID.
SELECT r.id, r.public_id, r.series_key, r.air_start,
       CAST(COALESCE(r.title, '') AS TEXT) AS title, CAST(COALESCE(r.subtitle, '') AS TEXT) AS subtitle,
       CAST(COALESCE(m.match, 'none') AS TEXT) AS meta_match, CAST(COALESCE(m.media, '') AS TEXT) AS meta_media,
       CAST(COALESCE(m.original_title, '') AS TEXT) AS original_title,
       CAST(COALESCE((SELECT group_concat(json_extract(t.value, '$.title'), char(10)) FROM json_each(m.texts) AS t), '') AS TEXT) AS titles,
       CAST(COALESCE((SELECT group_concat(json_extract(t.value, '$.title'), char(10)) FROM json_each(m.episode_texts) AS t), '') AS TEXT) AS episode_titles
FROM recordings AS r
JOIN visible_recordings AS v ON v.recording_id = r.id AND v.profile_id = @profile_id
LEFT JOIN recording_meta AS m ON m.recording_id = r.id
WHERE r.account_id = @account_id
  AND (CAST(@away AS INTEGER) = 0 OR (r.home_only = 0 AND (r.channel_id IS NULL
       OR r.channel_id NOT IN (SELECT j.value FROM json_each(@hidden_channels) AS j))))
  AND r.state IN ('completed', 'incomplete', 'failed', 'cancelled')
ORDER BY r.air_start DESC, r.public_id DESC;

-- name: ListVisibleLibraryRecordingsByID :many
-- The rows of one page of the search (ids, a JSON array, from ListVisibleLibraryRecordings), again
-- under every rule of the view library, the newest broadcast first.
SELECT r.*
FROM recordings AS r
JOIN visible_recordings AS v ON v.recording_id = r.id AND v.profile_id = @profile_id
WHERE r.account_id = @account_id
  AND (CAST(@away AS INTEGER) = 0 OR (r.home_only = 0 AND (r.channel_id IS NULL
       OR r.channel_id NOT IN (SELECT j.value FROM json_each(@hidden_channels) AS j))))
  AND r.state IN ('completed', 'incomplete', 'failed', 'cancelled')
  AND r.id IN (SELECT i.value FROM json_each(@ids) AS i)
ORDER BY r.air_start DESC, r.public_id DESC;

-- name: ListRecordingProfileNames :many
-- The names of the profiles of an account: the profile that ordered a recording or created a rule
-- (createdByProfile, V-1 of concept 32 section 13.4). Only profiles of the account of the session
-- (section 9.2).
SELECT id, name FROM profiles WHERE account_id = @account_id;

-- name: ListAccountSeriesKeys :many
-- The group keys of the recordings of an account: a key from outside (an HMAC per account, never
-- the stored key) is compared with each to find its group; the recordings then come through
-- ListVisibleSeriesRecordings.
SELECT DISTINCT series_key FROM recordings WHERE account_id = @account_id AND series_key IS NOT NULL;

-- name: ListVisibleSeriesRecordings :many
-- The recordings of one series in the view library by season and episode (unknown ones last), then
-- by broadcast; the public id breaks a tie.
SELECT sqlc.embed(r) FROM recordings AS r
JOIN visible_recordings AS v ON v.recording_id = r.id AND v.profile_id = @profile_id
WHERE r.account_id = @account_id
  AND (CAST(@away AS INTEGER) = 0 OR (r.home_only = 0 AND (r.channel_id IS NULL
       OR r.channel_id NOT IN (SELECT j.value FROM json_each(@hidden_channels) AS j))))
  AND r.state IN ('completed', 'incomplete', 'failed', 'cancelled')
  AND r.series_key = @series_key
  AND (COALESCE(r.season, 10000) > CAST(@after_season AS INTEGER)
    OR (COALESCE(r.season, 10000) = CAST(@after_season AS INTEGER)
      AND (COALESCE(r.episode, 100000) > CAST(@after_episode AS INTEGER)
        OR (COALESCE(r.episode, 100000) = CAST(@after_episode AS INTEGER)
          AND (r.air_start > @after_time OR (r.air_start = @after_time AND r.public_id > @after_public_id))))))
ORDER BY COALESCE(r.season, 10000), COALESCE(r.episode, 100000), r.air_start, r.public_id
LIMIT @page;

-- name: CountVisibleSeriesRecordings :one
SELECT COUNT(*) FROM recordings AS r
JOIN visible_recordings AS v ON v.recording_id = r.id AND v.profile_id = @profile_id
WHERE r.account_id = @account_id
  AND (CAST(@away AS INTEGER) = 0 OR (r.home_only = 0 AND (r.channel_id IS NULL
       OR r.channel_id NOT IN (SELECT j.value FROM json_each(@hidden_channels) AS j))))
  AND r.state IN ('completed', 'incomplete', 'failed', 'cancelled')
  AND r.series_key = @series_key;

-- The marker "abgesagt" of a series rule (section 7.1, package 3b part 2).

-- name: MarkRecordingCancelled :execrows
-- A recording of a rule that is cancelled before it has data stays as the marker until the end of
-- its window, so the rule does not plan it again (K32-T-32). The state is the one the caller saw.
UPDATE recordings SET updated_at = @now, state = 'cancelled', reason = 'stopped_by_user', cancelled_marker = 1,
                      ended_at = @now
WHERE id = @id AND state = @state AND rule_id IS NOT NULL AND cancelled_marker = 0;

-- name: DeleteExpiredMarkers :execrows
DELETE FROM recordings WHERE cancelled_marker = 1 AND window_end <= @now;

-- Following the programme data (section 7.4, package 3b part 2).

-- name: ListFollowedRecordings :many
-- What follows the programme data: the recordings of the origin given with a programme that are
-- planned, wait or run, and the markers "abgesagt".
SELECT * FROM recordings
WHERE sandbox_origin = @sandbox_origin AND programme_start IS NOT NULL
  AND (state IN ('planned', 'waiting', 'recording') OR cancelled_marker = 1)
ORDER BY id;

-- name: ParkRecording :execrows
-- Following writes in one transaction after every row has its target (section 7.4): a row that
-- moves first leaves its start for a value no programme has (the negative row id), then takes its
-- new one, so a chain or a swap of programmes never meets a unique condition on the way.
UPDATE recordings SET programme_start = -id
WHERE id = @id AND state = @state AND cancelled_marker = @cancelled_marker AND programme_start = @old_start;

-- name: MoveRecording :execrows
-- A planned recording or a marker takes the times the programme has now, in both directions; the
-- row must still be in the state and at the start the caller saw.
UPDATE recordings SET updated_at = @now, programme_start = @programme_start, programme_end = @programme_end,
                      air_start = @air_start, air_end = @air_end, window_start = @window_start, window_end = @window_end,
                      programme_lost = 0
WHERE id = @id AND state = @state AND cancelled_marker = @cancelled_marker AND programme_start = @old_start;

-- name: RefreshRecordingCopy :execrows
-- A planned recording whose programme was found again takes what the programme data say about it now
-- (section 7.4). The caller keeps a value the new data do not have; the metadata (recording_meta) are
-- not touched.
UPDATE recordings SET updated_at = @now, title = @title, subtitle = @subtitle, description = @description, season = @season,
                      episode = @episode, episode_id = @episode_id, series_id = @series_id, categories = @categories,
                      year = @year, series_key = @series_key
WHERE id = @id AND state = 'planned' AND cancelled_marker = 0;

-- name: ExtendRecording :execrows
-- A waiting or running recording only gets longer, never shorter (section 7.4).
UPDATE recordings SET updated_at = @now, programme_end = @programme_end, air_end = @air_end, window_end = @window_end,
                      programme_lost = 0
WHERE id = @id AND state IN ('waiting', 'recording') AND window_end < @window_end;

-- name: SetRecordingProgrammeLost :execrows
UPDATE recordings SET updated_at = @now, programme_lost = @programme_lost
WHERE id = @id AND programme_lost <> @programme_lost;

-- name: RemoveMovedRecording :execrows
-- A planned recording or a marker that would meet another row of the same programme after
-- following goes (section 7.4).
DELETE FROM recordings WHERE id = @id AND (state = 'planned' OR cancelled_marker = 1);

-- name: ListRuleEpisodes :many
-- What counts for the episodes of a rule (K32-T-32, K32-T-35): the recordings of the account and the
-- origin that are planned, wait or run, and those completed with the whole programme and a file. The
-- caller keeps those of the series.
SELECT id, state, title, subtitle, season, episode, episode_id, series_id FROM recordings
WHERE account_id = @account_id AND sandbox_origin = @sandbox_origin AND cancelled_marker = 0 AND deleting = 0
  AND (state IN ('planned', 'waiting', 'recording')
       OR (state = 'completed' AND whole_programme = 1 AND file_missing = 0));

-- name: FindRuleRecording :one
-- Whether the rule has a row at the programme start in any state, the marker included (K32-T-32).
SELECT COUNT(*) FROM recordings WHERE rule_id = @rule_id AND programme_start = @programme_start;
