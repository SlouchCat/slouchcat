-- The series rules of the TV recordings (concept 32 package 3b part 2, sections 7.6, 9.2 and 9.3;
-- package recording only, store/recordingq). Times are Unix milliseconds in UTC. The file is plain
-- ASCII: sqlc counts bytes when it rewrites parameters.
--
-- Every query a viewer's answer comes from joins visible_recording_rules with the profile of the
-- session and carries the account of the session; away from home (away = 1) a rule is hidden whose
-- channel was "Nur im Heimnetz" when it was created (home_only) or is so today (hidden_channels, a
-- JSON array), as a recording (section 9.5).

-- name: InsertRecordingRule :one
INSERT INTO recording_rules (public_id, account_id, profile_id, sandbox_origin, channel_id, channel_name, home_only,
                             epg_source_id, epg_channel_id, title, series_id, series_key, created_at, updated_at)
VALUES (@public_id, @account_id, @profile_id, @sandbox_origin, @channel_id, @channel_name, @home_only,
        @epg_source_id, @epg_channel_id, @title, @series_id, @series_key, @now, @now)
RETURNING id;

-- name: ListChannelRecordingRules :many
-- The rules of the account and the origin on a channel: the caller finds the one of a series.
SELECT * FROM recording_rules
WHERE account_id = @account_id AND sandbox_origin = @sandbox_origin AND channel_id = @channel_id
ORDER BY id;

-- name: CountRecordingRules :one
-- The rules of an account (the protection limit of K32-S-15).
SELECT COUNT(*) FROM recording_rules WHERE account_id = @account_id;

-- name: GetVisibleRecordingRule :one
SELECT sqlc.embed(u) FROM recording_rules AS u
JOIN visible_recording_rules AS v ON v.rule_id = u.id AND v.profile_id = @profile_id
WHERE u.public_id = @public_id AND u.account_id = @account_id
  AND (CAST(@away AS INTEGER) = 0 OR (u.home_only = 0 AND (u.channel_id IS NULL
       OR u.channel_id NOT IN (SELECT j.value FROM json_each(@hidden_channels) AS j))));

-- name: ListVisibleRecordingRules :many
SELECT sqlc.embed(u) FROM recording_rules AS u
JOIN visible_recording_rules AS v ON v.rule_id = u.id AND v.profile_id = @profile_id
WHERE u.account_id = @account_id
  AND (CAST(@away AS INTEGER) = 0 OR (u.home_only = 0 AND (u.channel_id IS NULL
       OR u.channel_id NOT IN (SELECT j.value FROM json_each(@hidden_channels) AS j))))
ORDER BY u.created_at, u.public_id;

-- name: ListVisibleRuleRecordings :many
-- The recordings of rules the profile may see (section 9.3: the next episode and the episodes there
-- are name only what it may see).
SELECT r.rule_id, r.public_id, r.state, r.air_start FROM recordings AS r
JOIN visible_recordings AS v ON v.recording_id = r.id AND v.profile_id = @profile_id
WHERE r.account_id = @account_id AND r.rule_id IS NOT NULL
  AND (CAST(@away AS INTEGER) = 0 OR (r.home_only = 0 AND (r.channel_id IS NULL
       OR r.channel_id NOT IN (SELECT j.value FROM json_each(@hidden_channels) AS j))))
ORDER BY r.window_start, r.public_id;

-- name: ListRecordingRules :many
-- Every rule of the origin given: what an application after the programme data works on.
SELECT * FROM recording_rules WHERE sandbox_origin = @sandbox_origin ORDER BY id;

-- name: GetRecordingRule :one
SELECT * FROM recording_rules WHERE id = @id;

-- name: SetRecordingRuleLimit :exec
UPDATE recording_rules SET limit_reached = @limit_reached, updated_at = @now
WHERE id = @id AND limit_reached <> @limit_reached;

-- name: CancelRuleRecordings :execrows
-- Deleting a rule cancels what of it has not begun (planned and waiting recordings, the markers);
-- running and kept recordings stay, and the trigger of migration 00112 empties their rule_id.
DELETE FROM recordings WHERE rule_id = @rule_id AND (state IN ('planned', 'waiting') OR cancelled_marker = 1);

-- name: DeleteRecordingRule :execrows
DELETE FROM recording_rules WHERE id = @id;

-- name: CountRecordingRulesByAccount :many
-- The administration: how many rules each account has (section 13.2).
SELECT account_id, COUNT(*) AS rules FROM recording_rules GROUP BY account_id;

-- The deletion of a profile (section 9.4): its recordings and rules go to the primary profile.

-- name: GetPrimaryRecordingProfile :one
SELECT id FROM profiles WHERE account_id = @account_id AND is_default = 1;

-- name: HandRecordingsOver :execrows
UPDATE recordings SET profile_id = @to_profile_id, updated_at = @now
WHERE account_id = @account_id AND profile_id = @from_profile_id;

-- name: HandRecordingRulesOver :execrows
UPDATE recording_rules SET profile_id = @to_profile_id, updated_at = @now
WHERE account_id = @account_id AND profile_id = @from_profile_id;
