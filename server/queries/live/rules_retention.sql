-- The recordings of the rules as the planner and the recording service keep them (package
-- store/liveq, concept 28 stage 6, 11-dvr.md 2.1, 8.2; 07-datenmodell.md 3.9; owner: package
-- live/dvr, P5; prefix Dvk). Times are Unix milliseconds.

-- name: DvkKeepLast :execrows
-- "Behalte die letzten N" (11 8.2, A-4; interpretation Z-11): of the recordings of a rule with
-- keep_last, the oldest by the start of the broadcast beyond N go to deleting; the purge removes
-- their files. Counted are completed and incomplete ones without the mark keep (failed and cancelled
-- ones with data do not count); never a kept, a running or a played one (a live session has it as its
-- source): a played one counts and stays, the rule is over N until the next run. Only recordings of
-- their own rule; with rule_id '' every rule.
UPDATE live_recordings SET state = 'deleting', rev = rev + 1, updated_at = @now
WHERE id IN (
    SELECT ranked.id FROM (
        SELECT r.id, rr.keep_last,
               row_number() OVER (PARTITION BY r.rule_id ORDER BY r.core_start DESC, r.id DESC) AS n
        FROM live_recordings AS r JOIN live_recording_rules AS rr ON rr.id = r.rule_id
        WHERE rr.keep_last IS NOT NULL AND r.keep = 0 AND r.state IN ('completed', 'incomplete')
          AND (CAST(@rule_id AS TEXT) = '' OR r.rule_id = CAST(@rule_id AS TEXT))
    ) AS ranked
    WHERE ranked.n > ranked.keep_last)
  AND keep = 0 AND state IN ('completed', 'incomplete')
  AND NOT EXISTS (SELECT 1 FROM live_sessions AS s WHERE s.recording_id = live_recordings.id AND s.ended_at IS NULL);

-- name: DvkSuspendRules :execrows
-- The right Aufnahmen went off (E-28-41 (a), 07 10.6): the active rules of the profile rest; a rule
-- whose channel went stays channel_gone. updated_at moves on, so a running expand drops its run (M-6).
UPDATE live_recording_rules SET state = 'suspended', updated_at = max(CAST(@now AS INTEGER), updated_at + 1)
WHERE profile_id = @profile_id AND state = 'active';

-- name: DvkWakeRules :execrows
-- The right came back: the resting rules of the profile are active again (expand plans them).
UPDATE live_recording_rules SET state = 'active', updated_at = max(CAST(@now AS INTEGER), updated_at + 1)
WHERE profile_id = @profile_id AND state = 'suspended';
