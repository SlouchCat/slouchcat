-- The access of a profile to a recording (package store/liveq, concept 28 stage 5, 07-datenmodell.md
-- 4.3, 4.4, 5.3; 11-dvr.md 7; 12 SM-37; owner: package live/dvr, P5). One rule, written into every
-- statement of this file the same way (RD-18): the row belongs to the profile @profile_id, OR
-- @primary is 1 (the session's profile is the primary profile of the account @account_id) and the
-- row was made by a profile with an age limit (owner_age_limited, E-28-07 part A (b)) that still has
-- one today: the lower of its and its account's ceiling is below 18 (part B (a)). A row in deleting
-- is never found. What the primary profile may do with such a row (read appointments only, play
-- only with its own right, A-12) is the service's decision; a row this rule does not find is 404.

-- name: DvpAccess :one
SELECT sqlc.embed(r), p.name AS owner_name
FROM live_recordings AS r
JOIN profiles AS p ON p.id = r.profile_id
JOIN accounts AS a ON a.id = p.account_id
WHERE r.id = @id AND r.state <> 'deleting'
  AND (r.profile_id = @profile_id
       OR (CAST(@primary AS INTEGER) = 1 AND r.account_id = @account_id AND p.account_id = @account_id AND r.profile_id <> @profile_id
           AND r.owner_age_limited = 1 AND min(p.max_rating, a.max_rating) < 18));

-- name: DvpList :many
-- One page of the recordings of the profile @target as the session sees them (LS-08, LS-11, LS-14):
-- @target is the own profile or a profile with an age limit of the primary profile. @library 1 is
-- the recordings (waiting, running and ended), 0 the appointments (scheduled, suspended, waiting).
-- @states and @kinds are comma-separated filters ('' = all), @q a part of the title; @sort the order
-- (newest: the latest first, in the appointments the next first); @rule_id '' or the rule of the rows
-- (stage 6, LS-08 stack of a rule).
SELECT sqlc.embed(r),
       CAST(CASE CAST(@sort AS TEXT) WHEN 'channel' THEN r.channel_name WHEN 'title' THEN r.title ELSE '' END AS TEXT) AS sort_text,
       CAST(CASE CAST(@sort AS TEXT) WHEN 'oldest' THEN r.core_start WHEN 'size' THEN -r.bytes
                 WHEN 'expiring' THEN coalesce(r.ended_at + r.retention_days * 86400000, 9223372036854775807)
                 WHEN 'newest' THEN CASE WHEN CAST(@library AS INTEGER) = 0 THEN r.core_start ELSE -r.core_start END
                 ELSE 0 END AS INTEGER) AS sort_num
FROM live_recordings AS r
JOIN profiles AS p ON p.id = r.profile_id
JOIN accounts AS a ON a.id = p.account_id
WHERE r.profile_id = @target AND r.state <> 'deleting'
  AND (r.profile_id = @profile_id
       OR (CAST(@primary AS INTEGER) = 1 AND r.account_id = @account_id AND p.account_id = @account_id AND r.profile_id <> @profile_id
           AND r.owner_age_limited = 1 AND min(p.max_rating, a.max_rating) < 18))
  AND ((CAST(@library AS INTEGER) = 1 AND r.state NOT IN ('scheduled', 'suspended'))
       OR (CAST(@library AS INTEGER) = 0 AND r.state IN ('scheduled', 'suspended', 'waiting')))
  AND (CAST(@states AS TEXT) = '' OR instr(',' || CAST(@states AS TEXT) || ',', ',' || r.state || ',') > 0)
  AND (CAST(@kinds AS TEXT) = '' OR instr(',' || CAST(@kinds AS TEXT) || ',', ',' || r.kind || ',') > 0)
  AND (CAST(@q AS TEXT) = '' OR instr(lower(r.title), lower(CAST(@q AS TEXT))) > 0)
  AND (CAST(@rule_id AS TEXT) = '' OR r.rule_id = CAST(@rule_id AS TEXT))
ORDER BY sort_text, sort_num, r.core_start DESC, r.id
LIMIT @lim OFFSET @off;

-- name: DvpListCounts :one
-- The numbers of the filter bar of LS-08 and the total of the page query (same rule and filters).
SELECT CAST(count(*) AS INTEGER) AS total,
       CAST(ifnull(sum(r.state IN ('waiting', 'recording', 'recording_gap')), 0) AS INTEGER) AS running,
       CAST(ifnull(sum(r.state = 'completed'), 0) AS INTEGER) AS completed,
       CAST(ifnull(sum(r.state = 'incomplete'), 0) AS INTEGER) AS incomplete,
       CAST(ifnull(sum(r.state = 'failed'), 0) AS INTEGER) AS failed
FROM live_recordings AS r
JOIN profiles AS p ON p.id = r.profile_id
JOIN accounts AS a ON a.id = p.account_id
WHERE r.profile_id = @target AND r.state <> 'deleting'
  AND (r.profile_id = @profile_id
       OR (CAST(@primary AS INTEGER) = 1 AND r.account_id = @account_id AND p.account_id = @account_id AND r.profile_id <> @profile_id
           AND r.owner_age_limited = 1 AND min(p.max_rating, a.max_rating) < 18))
  AND ((CAST(@library AS INTEGER) = 1 AND r.state NOT IN ('scheduled', 'suspended'))
       OR (CAST(@library AS INTEGER) = 0 AND r.state IN ('scheduled', 'suspended', 'waiting')))
  AND (CAST(@states AS TEXT) = '' OR instr(',' || CAST(@states AS TEXT) || ',', ',' || r.state || ',') > 0)
  AND (CAST(@kinds AS TEXT) = '' OR instr(',' || CAST(@kinds AS TEXT) || ',', ',' || r.kind || ',') > 0)
  AND (CAST(@q AS TEXT) = '' OR instr(lower(r.title), lower(CAST(@q AS TEXT))) > 0)
  AND (CAST(@rule_id AS TEXT) = '' OR r.rule_id = CAST(@rule_id AS TEXT));

-- name: DvpAgeLimitedProfiles :many
-- The profiles of the account with an age limit today besides the primary one (LS-14), with the
-- number and size of the recordings the access rule lets the primary profile reach, and their
-- appointments and, from stage 6, its rules (both only shown with the own right Live-TV of the primary
-- profile).
SELECT p.id, p.name, p.accent,
       CAST((SELECT count(*) FROM live_recordings AS r WHERE r.profile_id = p.id AND r.owner_age_limited = 1
             AND r.state NOT IN ('scheduled', 'suspended', 'deleting')
             AND (r.state <> 'cancelled' OR r.bytes > 0 OR EXISTS (SELECT 1 FROM live_recording_parts AS q WHERE q.recording_id = r.id AND q.state <> 'missing'))) AS INTEGER) AS recordings,
       CAST((SELECT ifnull(sum(r.bytes), 0) FROM live_recordings AS r WHERE r.profile_id = p.id AND r.owner_age_limited = 1
             AND r.state NOT IN ('scheduled', 'suspended', 'deleting')) AS INTEGER) AS bytes,
       CAST((SELECT count(*) FROM live_recordings AS r WHERE r.profile_id = p.id AND r.owner_age_limited = 1
             AND r.state IN ('scheduled', 'suspended', 'waiting')) AS INTEGER) AS scheduled,
       CAST((SELECT count(*) FROM live_recording_rules AS lr WHERE lr.profile_id = p.id) AS INTEGER) AS rules
FROM profiles AS p JOIN accounts AS a ON a.id = p.account_id
WHERE p.account_id = @account_id AND p.is_default = 0 AND min(p.max_rating, a.max_rating) < 18
ORDER BY p.name, p.id;

-- name: DvpProfileOf :one
-- A profile of the account with its age limit today (for the target of a list or of the usage).
SELECT p.id, p.name, CAST(min(p.max_rating, a.max_rating) < 18 AS INTEGER) AS age_limited, p.is_default
FROM profiles AS p JOIN accounts AS a ON a.id = p.account_id
WHERE p.id = @id AND p.account_id = @account_id;

-- name: DvpProfileUsage :one
-- Number and size of the recordings of a profile for the dialog that deletes it (DR-04); a cancelled
-- one without data (no bytes, no part that is not missing) is no recording, as in LiveAccountUsage.
SELECT CAST(count(*) AS INTEGER) AS recordings, CAST(ifnull(sum(r.bytes), 0) AS INTEGER) AS bytes
FROM live_recordings AS r
WHERE r.profile_id = @profile_id AND r.state NOT IN ('scheduled', 'suspended', 'deleting')
  AND (r.state <> 'cancelled' OR r.bytes > 0 OR EXISTS (SELECT 1 FROM live_recording_parts AS q WHERE q.recording_id = r.id AND q.state <> 'missing'));

-- name: DvpOwnActive :many
-- The own appointments and running recordings of a profile (LS-12, LS-01), by start.
SELECT * FROM live_recordings
WHERE profile_id = @profile_id AND state IN ('scheduled', 'suspended', 'waiting', 'recording', 'recording_gap')
ORDER BY core_start, id;
