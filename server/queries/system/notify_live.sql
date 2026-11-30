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
