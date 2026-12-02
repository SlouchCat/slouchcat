-- The recordings and the programme guide (concept 28 stage 5, P11; 11-dvr.md 2.3, 09-epg.md 6.3,
-- 08-api.md 3.4): the part of the run livetv.epg.reconcile that finds the programme references of
-- the recordings again after an import, and the own recording of a programme on its details page
-- (LiveProgramme.mine). reconcile writes core times only while the row is scheduled; a running
-- recording only gets a later end, never an earlier one and never another start.

-- name: DvcToReconcile :many
-- Every appointment and running recording with a programme reference, by channel and start: the
-- run reads the programmes of each channel once. Stage 6 (RD-09): an appointment of a rule the
-- profile left out too, so its key follows a moved programme and the airing stays left out.
SELECT * FROM live_recordings
WHERE (state IN ('scheduled', 'waiting', 'recording', 'recording_gap')
       OR (kind = 'rule' AND state = 'cancelled' AND cancel_reason = 'skipped'))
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
-- as the guide shows it, like the reminders (GuideOpenReminderID). Stage 6: an appointment of a rule
-- is one too, with its rule (mine.ruleId).
SELECT id, state, rule_id FROM live_recordings
WHERE profile_id = @profile_id AND channel_id = @channel_id AND prog_start_utc = @start_utc
  AND prog_title_norm = @title_norm AND kind IN ('single', 'rule') AND state NOT IN ('cancelled', 'deleting')
ORDER BY created_at DESC, id
LIMIT 1;

-- Stage 6 (11 2.1 RD-09, plan of stage 6 review M-5): the key of a moved appointment of a rule.

-- name: DvcRuleKeyHolder :one
-- The other row of the rule that holds the key a moved appointment of the rule takes.
SELECT * FROM live_recordings WHERE rule_id = @rule_id AND rule_key = @rule_key AND id <> @id;

-- name: DvcSetRuleKey :execrows
-- The moved appointment takes the key of its new start, in the transaction of the move; so does a
-- left out one.
UPDATE live_recordings SET rule_key = @rule_key
WHERE id = @id AND kind = 'rule' AND (state = 'scheduled' OR (state = 'cancelled' AND cancel_reason = 'skipped'));

-- name: DvcMoveSkipped :execrows
-- A left out appointment of a rule follows its moved programme like DvcMove, so it stands until the
-- end of the airing (07 3.9, W-17); the planner has nothing of it, nobody is told.
UPDATE live_recordings
SET core_start = @core_start, core_end = @core_end, prog_start_utc = @core_start, prog_stop_utc = sqlc.narg('prog_stop_utc'),
    prog_title = @prog_title, prog_title_norm = @prog_title_norm, prog_subtitle = sqlc.narg('prog_subtitle'),
    prog_episode_ns = sqlc.narg('prog_episode_ns'), prog_episode_onscreen = sqlc.narg('prog_episode_onscreen'),
    prog_ext_id = sqlc.narg('prog_ext_id'), prog_match_state = 'moved_auto', rev = rev + 1, updated_at = @now
WHERE id = @id AND rev = @rev AND kind = 'rule' AND state = 'cancelled' AND cancel_reason = 'skipped';

-- name: DvcCancelRuleDouble :execrows
-- Of two appointments of a rule with one key the younger goes, cancelled with the reason merged like
-- a double of a merge (rev + 1); expand removes the row once its time is over. A null key keeps its
-- own, else it hands it back (r:<id>).
UPDATE live_recordings
SET state = 'cancelled', cancel_reason = 'merged', rule_key = coalesce(sqlc.narg('rule_key'), rule_key),
    updated_at = @now, ended_at = @now, rev = rev + 1
WHERE id = @id AND rev = @rev AND kind = 'rule' AND state IN ('scheduled', 'suspended');
