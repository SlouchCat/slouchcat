-- The recordings and the programme guide (concept 28 stage 5, P11; 11-dvr.md 2.3, 09-epg.md 6.3,
-- 08-api.md 3.4): the part of the run livetv.epg.reconcile that finds the programme references of
-- the recordings again after an import, and the own recording of a programme on its details page
-- (LiveProgramme.mine). reconcile writes core times only while the row is scheduled; a running
-- recording only gets a later end, never an earlier one and never another start.

-- name: DvcToReconcile :many
-- Every appointment and running recording with a programme reference, by channel and start: the
-- run reads the programmes of each channel once.
SELECT * FROM live_recordings
WHERE state IN ('scheduled', 'waiting', 'recording', 'recording_gap')
  AND channel_id IS NOT NULL AND prog_start_utc IS NOT NULL AND prog_title_norm IS NOT NULL
ORDER BY channel_id, prog_start_utc, id;

-- name: DvcMark :execrows
-- The match state of an appointment whose times stay (exact with the same end, ambiguous,
-- missing); the planner does not care, so rev stays.
UPDATE live_recordings SET prog_match_state = @prog_match_state, updated_at = @now
WHERE id = @id AND rev = @rev AND state = 'scheduled';

-- name: DvcSetEnd :execrows
-- The programme of the reference ends at another time (exact): an appointment takes the new end,
-- a running recording only a later one (15 LA-14: extended, never shortened). The expected size of
-- a running recording stays as its start charged it.
UPDATE live_recordings
SET core_end = @core_end, prog_stop_utc = @core_end, prog_match_state = @prog_match_state,
    expected_bytes = CASE WHEN state = 'scheduled' THEN sqlc.narg('expected_bytes') ELSE expected_bytes END,
    rev = rev + 1, updated_at = @now
WHERE id = @id AND rev = @rev AND core_end IS NOT NULL AND core_start < @core_end
  AND (state = 'scheduled' OR (state IN ('waiting', 'recording', 'recording_gap') AND core_end < @core_end));

-- name: DvcMove :execrows
-- The programme was found again at another time or under another title (moved_auto): the core
-- times of the appointment follow it, pre- and post-roll stay; the start before stays for LS-11
-- when the start changed.
UPDATE live_recordings
SET prev_core_start = CASE WHEN core_start <> @core_start THEN core_start ELSE prev_core_start END,
    adjusted_at = CASE WHEN core_start <> @core_start THEN @now ELSE adjusted_at END,
    core_start = @core_start, core_end = @core_end, prog_start_utc = @core_start, prog_stop_utc = sqlc.narg('prog_stop_utc'),
    prog_title = @prog_title, prog_title_norm = @prog_title_norm, prog_subtitle = sqlc.narg('prog_subtitle'),
    prog_episode_ns = sqlc.narg('prog_episode_ns'), prog_episode_onscreen = sqlc.narg('prog_episode_onscreen'),
    prog_ext_id = sqlc.narg('prog_ext_id'), prog_match_state = 'moved_auto', expected_bytes = sqlc.narg('expected_bytes'),
    rev = rev + 1, updated_at = @now
WHERE id = @id AND rev = @rev AND state = 'scheduled';

-- name: DvcDropDouble :execrows
-- The moved programme is one the profile has an appointment of already (live_recordings_single_once):
-- this appointment has no data and goes, like a cancelled single appointment (11 3.6).
DELETE FROM live_recordings WHERE id = @id AND rev = @rev AND state = 'scheduled';

-- name: GuideOwnRecording :one
-- The recording of the profile of one programme (LiveProgramme.mine): the reference stores the start
-- as the guide shows it, like the reminders (GuideOpenReminderID).
SELECT id, state FROM live_recordings
WHERE profile_id = @profile_id AND channel_id = @channel_id AND prog_start_utc = @start_utc
  AND prog_title_norm = @title_norm AND kind = 'single' AND state NOT IN ('cancelled', 'deleting')
ORDER BY created_at DESC, id
LIMIT 1;
