-- Live TV stage 5 "Aufnahmen", eighth amendment to question 37 (1 December 2026, concept 28
-- 07-datenmodell.md 3.11): the inbox learns the kind live_channel_gone. When a channel is deleted
-- (07 10.4), its appointments are cancelled with the reason channel_deleted, and every profile that
-- had one gets one entry per channel with the number of its cancelled appointments (live_detail).
-- The kind is a live kind like the others of 00093: it carries live_detail and points at no item and
-- no wish; live_ref stays empty (no single recording). notifications carries its kinds in a CHECK
-- constraint, which SQLite cannot change, so the table is rebuilt after the template; every row and
-- every index of 00093 is kept.

-- +goose Up
-- +goose NO TRANSACTION
PRAGMA foreign_keys=OFF;
BEGIN;

CREATE TABLE notifications_new (
    id          INTEGER PRIMARY KEY,
    profile_id  INTEGER NOT NULL REFERENCES profiles(id) ON DELETE CASCADE,
    kind        TEXT    NOT NULL CHECK (kind IN (
                    'new_episode', 'wish_available', 'wish_season_available', 'wish_approved',
                    'wish_declined', 'wish_failed',
                    'live_reminder', 'live_reminder_dropped',
                    'live_recording_done', 'live_recording_incomplete', 'live_recording_failed',
                    'live_recording_rejected', 'live_quota_rejected_profile', 'live_schedule_moved',
                    'live_schedule_unclear', 'live_schedule_conflict',
                    'live_recording_deleted', 'live_channel_gone',
                    'profile_pin_changed')),
    item_id     TEXT    REFERENCES items(id) ON DELETE CASCADE,
    parent_id   TEXT    REFERENCES items(id) ON DELETE SET NULL,
    wish_id     INTEGER REFERENCES wishes(id) ON DELETE CASCADE,
    live_ref    TEXT    CHECK (live_ref IS NULL OR length(live_ref) = 26),
    live_detail TEXT    CHECK (live_detail IS NULL OR json_valid(live_detail)),
    -- 'episode:<item_id>', 'wish:<id>:...' (00070), 'live:<ref>:<kind>', 'live:channel:<id>:<time>', 'pin:<time>'
    dedupe_key  TEXT    NOT NULL CHECK (dedupe_key <> ''),
    created_at  INTEGER NOT NULL,
    read_at     INTEGER,
    UNIQUE (profile_id, dedupe_key),
    CHECK ((kind GLOB 'live_*') = (live_detail IS NOT NULL)),
    CHECK (kind GLOB 'live_*' OR live_ref IS NULL),
    CHECK (kind IN ('new_episode', 'profile_pin_changed') OR kind GLOB 'live_*' OR wish_id IS NOT NULL),
    CHECK (kind <> 'new_episode' OR (item_id IS NOT NULL AND wish_id IS NULL)),
    CHECK (item_id IS NOT NULL OR wish_id IS NOT NULL OR kind GLOB 'live_*' OR kind = 'profile_pin_changed'),
    CHECK ((kind NOT GLOB 'live_*' AND kind <> 'profile_pin_changed')
           OR (item_id IS NULL AND parent_id IS NULL AND wish_id IS NULL))
) STRICT;

INSERT INTO notifications_new (id, profile_id, kind, item_id, parent_id, wish_id, live_ref, live_detail,
                               dedupe_key, created_at, read_at)
SELECT id, profile_id, kind, item_id, parent_id, wish_id, live_ref, live_detail, dedupe_key, created_at, read_at
FROM notifications;

DROP TABLE notifications;
ALTER TABLE notifications_new RENAME TO notifications;

CREATE INDEX notifications_inbox ON notifications (profile_id, created_at DESC, id DESC);
CREATE INDEX notifications_unread ON notifications (profile_id, read_at);
CREATE INDEX notifications_item ON notifications (item_id);
CREATE INDEX notifications_parent ON notifications (parent_id);
CREATE INDEX notifications_wish ON notifications (wish_id);
CREATE INDEX notifications_live ON notifications (live_ref) WHERE live_ref IS NOT NULL;

COMMIT;
PRAGMA foreign_key_check;
PRAGMA foreign_keys=ON;
