-- The live TV entries of the inbox and the switch for titles in messages (package notify, concept
-- 28 stage 2, 07-datenmodell.md 3.11, 09 10). A live entry points at no item and no wish; live_ref
-- is the id of the reminder and live_detail the JSON the inbox shows. Times are Unix milliseconds.

-- name: NotifyLiveInsert :execrows
-- One entry per profile and dedupe key ('live:<ref>:<kind>'); a second one inserts nothing.
INSERT OR IGNORE INTO notifications (profile_id, kind, live_ref, live_detail, dedupe_key, created_at)
VALUES (@profile_id, @kind, @live_ref, @live_detail, @dedupe_key, @now);

-- name: NotifyLiveUpsert :exec
-- "Sendung verschoben" (live_schedule_moved, stage 2 interpretation Z-3, RD-25): a later move of
-- the same reminder replaces the entry and makes it unread and new again.
INSERT INTO notifications (profile_id, kind, live_ref, live_detail, dedupe_key, created_at)
VALUES (@profile_id, @kind, @live_ref, @live_detail, @dedupe_key, @now)
ON CONFLICT (profile_id, dedupe_key) DO UPDATE
SET live_detail = excluded.live_detail, created_at = excluded.created_at, read_at = NULL;

-- name: NotifyLiveProfile :one
-- The profile of a live message: its language, whether it has a PIN, its switch for titles in
-- messages outside the bell (SM-56) and the right "Live-TV" of profile and account.
SELECT p.id, p.account_id, p.language, p.pin_hash IS NOT NULL AS has_pin, p.live_notify_titles,
       CAST(a.can_live_tv = 1 AND p.can_live_tv = 1 AS INTEGER) AS has_right
FROM profiles AS p
JOIN accounts AS a ON a.id = p.account_id
WHERE p.id = @id;

-- name: NotifyLiveTitlesSet :exec
UPDATE profiles SET live_notify_titles = @live_notify_titles WHERE id = @id;

-- name: NotifyLiveQuotaPrimary :one
-- The primary profile of the account of the profile owner_id, for the message "Kontingent voll" to it
-- (live_quota_rejected_profile, concept 28 stage 5, RD-07, 07 3.11): its id and language, the name of
-- the owner, and owner_limited, which is 1 only when the recording was made by a profile with an age
-- limit (owner_age_limited) that still has one today; only then may the entry name title, channel and
-- time. A recording that is gone counts as without an age limit.
SELECT pp.id, pp.language, p.name AS owner_name,
       CAST(COALESCE((SELECT r.owner_age_limited FROM live_recordings AS r WHERE r.id = @recording_id), 0) = 1
            AND min(p.max_rating, a.max_rating) < 18 AS INTEGER) AS owner_limited
FROM profiles AS p
JOIN accounts AS a ON a.id = p.account_id
JOIN profiles AS pp ON pp.account_id = p.account_id AND pp.is_default = 1
WHERE p.id = @owner_id;
