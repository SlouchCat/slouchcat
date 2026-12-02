-- The access of a profile to the rules (package store/liveq, concept 28 stage 6, 07-datenmodell.md
-- 3.9, 4.3; 11-dvr.md 7; 12 SM-37; owner: package live/dvr, P3). One rule, written into every
-- statement of this file the same way (RD-18, ListChildLiveRecordingRules of 07 4.3): the rule belongs
-- to the profile @profile_id, OR @primary is 1 (the session's profile is the primary profile of the
-- account @account_id) and the rule belongs to another profile of that account that has an age limit
-- today: the lower of its and its account's ceiling is below 18. A rule carries no owner_age_limited;
-- only the limit of today counts. What the primary profile may do (read only, with its own Live-TV)
-- is the service's decision; a rule this rule does not find is 404.

-- name: DvqAccess :one
SELECT sqlc.embed(r), p.name AS owner_name, CAST(ifnull(c.name, '') AS TEXT) AS channel_name
FROM live_recording_rules AS r
JOIN profiles AS p ON p.id = r.profile_id
JOIN accounts AS a ON a.id = p.account_id
LEFT JOIN live_channels AS c ON c.id = r.channel_id
WHERE r.id = @id
  AND (r.profile_id = @profile_id
       OR (CAST(@primary AS INTEGER) = 1 AND r.account_id = @account_id AND p.account_id = @account_id AND r.profile_id <> @profile_id
           AND p.is_default = 0 AND min(p.max_rating, a.max_rating) < 18));

-- name: DvqList :many
-- One page of the rules of the profile @target as the session sees them (LS-11, LS-14), by name;
-- @kind '' is both kinds.
SELECT sqlc.embed(r), p.name AS owner_name, CAST(ifnull(c.name, '') AS TEXT) AS channel_name
FROM live_recording_rules AS r
JOIN profiles AS p ON p.id = r.profile_id
JOIN accounts AS a ON a.id = p.account_id
LEFT JOIN live_channels AS c ON c.id = r.channel_id
WHERE r.profile_id = @target
  AND (r.profile_id = @profile_id
       OR (CAST(@primary AS INTEGER) = 1 AND r.account_id = @account_id AND p.account_id = @account_id AND r.profile_id <> @profile_id
           AND p.is_default = 0 AND min(p.max_rating, a.max_rating) < 18))
  AND (CAST(@kind AS TEXT) = '' OR r.kind = CAST(@kind AS TEXT))
ORDER BY r.name, r.id
LIMIT @lim OFFSET @off;

-- name: DvqCount :one
-- The total of DvqList (same rule and filter).
SELECT CAST(count(*) AS INTEGER) AS total
FROM live_recording_rules AS r
JOIN profiles AS p ON p.id = r.profile_id
JOIN accounts AS a ON a.id = p.account_id
WHERE r.profile_id = @target
  AND (r.profile_id = @profile_id
       OR (CAST(@primary AS INTEGER) = 1 AND r.account_id = @account_id AND p.account_id = @account_id AND r.profile_id <> @profile_id
           AND p.is_default = 0 AND min(p.max_rating, a.max_rating) < 18))
  AND (CAST(@kind AS TEXT) = '' OR r.kind = CAST(@kind AS TEXT));

-- name: DvqCounts :one
-- The numbers of a rule (LS-11): its appointments, its recordings (running and ended, not left out,
-- not in deletion) and their bytes. @limited 1 counts only the rows made while the profile had an age
-- limit (the primary profile, 07 4.3, E-28-07 part A (b)).
SELECT CAST(ifnull(sum(state IN ('scheduled', 'suspended', 'waiting')), 0) AS INTEGER) AS scheduled,
       CAST(ifnull(sum(state IN ('recording', 'recording_gap', 'completed', 'incomplete', 'failed')), 0) AS INTEGER) AS recordings,
       CAST(ifnull(sum(CASE WHEN state IN ('recording', 'recording_gap', 'completed', 'incomplete', 'failed') THEN bytes END), 0)
            AS INTEGER) AS bytes
FROM live_recordings WHERE rule_id = @rule_id AND (CAST(@limited AS INTEGER) = 0 OR owner_age_limited = 1);

-- name: DvqUpcoming :many
-- The appointments of a rule by start (LS-11 opened: "naechste Termine"), at most @lim; @limited as in
-- DvqCounts.
SELECT * FROM live_recordings
WHERE rule_id = @rule_id AND state IN ('scheduled', 'suspended', 'waiting')
  AND (CAST(@limited AS INTEGER) = 0 OR owner_age_limited = 1)
ORDER BY core_start, id
LIMIT @lim;

-- name: DvqRuleBrief :one
-- The kind, the name and "Behalte die letzten N" of the rule of a recording (LS-09, LS-08).
SELECT kind, name, keep_last FROM live_recording_rules WHERE id = @id;

-- name: DvqSeries :many
-- The stacks of the rules among the recordings of the profile @target that the access rule of the
-- recordings lets the session reach (LS-08 "Testserie Beta, 6 Folgen", 14 3.8): per rule the number
-- of its recordings in the library (not appointments, not in deletion), their bytes, the finished
-- ones never watched, the incomplete ones, "Behalte die letzten N" of the rule and the start, channel
-- and picture of the newest recording (one with data before a failed or cancelled one; 0 or ''
-- without), with the logo hash of that channel as the viewers get it (visible, logo ok or queued),
-- by name. One query, the newest row by window.
WITH eps AS (
  SELECT r.rule_id, r.core_start, r.bytes, r.state, r.watched, r.position_ms, r.channel_id, r.channel_name,
         r.channel_number, r.image_key,
         CASE WHEN vc.logo_state IN ('ok', 'queued') THEN vc.logo_hash END AS logo_hash,
         row_number() OVER (PARTITION BY r.rule_id ORDER BY r.state IN ('failed', 'cancelled'), r.core_start DESC, r.id DESC) AS rn
  FROM live_recordings AS r
  JOIN profiles AS p ON p.id = r.profile_id
  JOIN accounts AS a ON a.id = p.account_id
  LEFT JOIN live_visible_channels AS vc ON vc.id = r.channel_id
  WHERE r.profile_id = @target AND r.rule_id IS NOT NULL AND r.state NOT IN ('scheduled', 'suspended', 'deleting')
    AND (r.profile_id = @profile_id
         OR (CAST(@primary AS INTEGER) = 1 AND r.account_id = @account_id AND p.account_id = @account_id AND r.profile_id <> @profile_id
             AND r.owner_age_limited = 1 AND min(p.max_rating, a.max_rating) < 18))
)
SELECT eps.rule_id AS rule_id, rr.name AS name, CAST(count(*) AS INTEGER) AS count,
       CAST(sum(eps.bytes) AS INTEGER) AS bytes, CAST(max(CASE WHEN eps.rn = 1 THEN eps.core_start END) AS INTEGER) AS latest_start,
       CAST(sum(CASE WHEN eps.state IN ('completed', 'incomplete') AND eps.watched = 0 AND coalesce(eps.position_ms, 0) = 0
                     THEN 1 ELSE 0 END) AS INTEGER) AS new_count,
       CAST(sum(CASE WHEN eps.state = 'incomplete' THEN 1 ELSE 0 END) AS INTEGER) AS incomplete_count,
       rr.keep_last AS keep_last,
       CAST(coalesce(max(CASE WHEN eps.rn = 1 THEN eps.channel_id END), 0) AS INTEGER) AS channel_id,
       CAST(coalesce(max(CASE WHEN eps.rn = 1 THEN eps.channel_name END), '') AS TEXT) AS channel_name,
       CAST(coalesce(max(CASE WHEN eps.rn = 1 THEN eps.channel_number END), 0) AS INTEGER) AS channel_number,
       CAST(coalesce(max(CASE WHEN eps.rn = 1 THEN eps.image_key END), '') AS TEXT) AS image_key,
       CAST(coalesce(max(CASE WHEN eps.rn = 1 THEN eps.logo_hash END), '') AS TEXT) AS logo_hash
FROM eps
JOIN live_recording_rules AS rr ON rr.id = eps.rule_id
GROUP BY eps.rule_id, rr.name, rr.keep_last
ORDER BY rr.name, eps.rule_id;

-- name: DvqKeepLastCount :one
-- The recordings "Behalte die letzten N" counts (interpretation Z-11): completed and incomplete
-- without "behalten".
SELECT CAST(count(*) AS INTEGER) AS n FROM live_recordings
WHERE rule_id = @rule_id AND state IN ('completed', 'incomplete') AND keep = 0;

-- name: DvqMarks :many
-- The episode marks of the latest rows of a rule with a programme (the list of LS-11 tells from them
-- whether episodes can be told, without asking the guide); @limited as in DvqCounts.
SELECT prog_episode_ns, prog_ext_id FROM live_recordings
WHERE rule_id = @rule_id AND prog_start_utc IS NOT NULL AND (CAST(@limited AS INTEGER) = 0 OR owner_age_limited = 1)
ORDER BY core_start DESC
LIMIT 20;

-- name: DvqProfileRules :one
-- The number of rules of a profile (the most it may have, interpretation of the build session).
SELECT CAST(count(*) AS INTEGER) AS n FROM live_recording_rules WHERE profile_id = @profile_id;
