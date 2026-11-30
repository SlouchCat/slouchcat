-- Live TV stage 2 "Programmzeitschrift" (concept 28, 07-datenmodell.md 3.11 and 11.2): the inbox and
-- the channel deliveries learn the live kinds. Both tables carry their kinds in a CHECK constraint,
-- which SQLite cannot change, so both are rebuilt after the template; every row is copied.
--
--   notifications  kind adds every live kind of the stages 2, 5 and 6 at once (one rebuild instead
--                  of three, pattern of 00070; the contract takes a value only with its producer,
--                  ADR 0009), with live_recording_deleted (E-28-43 (B)) and profile_pin_changed
--                  (E-28-63 (b)). live_ref is the id of the reminder, recording or rule (a ULID,
--                  without a foreign key, so the entry outlives its target); live_detail is the
--                  JSON the inbox shows. A live entry has live_detail and points at no item and no
--                  wish; profile_pin_changed has neither a reference nor a detail. The existing
--                  kinds keep their rules of 00070 (a new episode has an item and no wish, every
--                  wish kind has its wish).
--   deliveries     event adds live_reminder, live_recording_done and live_recording_failed
--                  (E-28-22 (a)); device_linked of 00084 stays, and so does pushed_to of 00085
--                  (the 07 3.11 draft forgets that column; it is copied here and stays the last
--                  column).
--   profiles       live_notify_titles: the profile itself chooses titles and channels in messages
--                  over e-mail, push and Telegram (SM-56); off for every existing profile. A
--                  profile with a PIN never gets them, which the sending checks on every message.
--   account_channels  live_reminder is appended to the push rows that are switched on (stage 2
--                  interpretation Z-9: e-mail and Telegram stay without it, the factory state of
--                  09 10.3); a row that has it already keeps one, enabled never changes.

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
                    'live_recording_deleted',
                    'profile_pin_changed')),
    item_id     TEXT    REFERENCES items(id) ON DELETE CASCADE,
    parent_id   TEXT    REFERENCES items(id) ON DELETE SET NULL,
    wish_id     INTEGER REFERENCES wishes(id) ON DELETE CASCADE,
    live_ref    TEXT    CHECK (live_ref IS NULL OR length(live_ref) = 26),
    live_detail TEXT    CHECK (live_detail IS NULL OR json_valid(live_detail)),
    -- 'episode:<item_id>', 'wish:<id>:...' (00070), 'live:<ref>:<kind>', 'pin:<time>'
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
SELECT id, profile_id, kind, item_id, parent_id, wish_id, NULL, NULL, dedupe_key, created_at, read_at
FROM notifications;

DROP TABLE notifications;
ALTER TABLE notifications_new RENAME TO notifications;

CREATE INDEX notifications_inbox ON notifications (profile_id, created_at DESC, id DESC);
CREATE INDEX notifications_unread ON notifications (profile_id, read_at);
CREATE INDEX notifications_item ON notifications (item_id);
CREATE INDEX notifications_parent ON notifications (parent_id);
CREATE INDEX notifications_wish ON notifications (wish_id);
CREATE INDEX notifications_live ON notifications (live_ref) WHERE live_ref IS NOT NULL;

CREATE TABLE deliveries_new (
    id         INTEGER PRIMARY KEY,
    account_id INTEGER NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    profile_id INTEGER REFERENCES profiles(id) ON DELETE SET NULL,
    channel    TEXT    NOT NULL CHECK (channel IN ('email', 'push', 'telegram')),
    event      TEXT    NOT NULL CHECK (event IN ('new_content', 'errors', 'invitations', 'announcements',
                                                 'wish_available', 'wish_status', 'wish_review',
                                                 'device_linked',
                                                 'live_reminder', 'live_recording_done',
                                                 'live_recording_failed')),
    source     TEXT,
    subject    TEXT    NOT NULL,
    body       TEXT    NOT NULL,
    link       TEXT,
    state      TEXT    NOT NULL DEFAULT 'queued' CHECK (state IN ('queued', 'sent', 'failed', 'skipped')),
    attempts   INTEGER NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    last_error TEXT,
    created_at INTEGER NOT NULL,
    sent_at    INTEGER,
    -- the push subscriptions a delivery reached, a JSON array of ids (00085); NULL = none yet
    pushed_to  TEXT    CHECK (pushed_to IS NULL OR json_valid(pushed_to))
) STRICT;

INSERT INTO deliveries_new (id, account_id, profile_id, channel, event, source, subject, body, link,
                            state, attempts, last_error, created_at, sent_at, pushed_to)
SELECT id, account_id, profile_id, channel, event, source, subject, body, link,
       state, attempts, last_error, created_at, sent_at, pushed_to
FROM deliveries;

DROP TABLE deliveries;
ALTER TABLE deliveries_new RENAME TO deliveries;

CREATE INDEX deliveries_state ON deliveries (state, created_at);
CREATE INDEX deliveries_account ON deliveries (account_id, created_at DESC);
CREATE INDEX deliveries_dedupe ON deliveries (event, source, created_at) WHERE source IS NOT NULL;

ALTER TABLE profiles ADD COLUMN live_notify_titles INTEGER NOT NULL DEFAULT 0
    CHECK (live_notify_titles IN (0, 1));

UPDATE account_channels
SET events = json_insert(events, '$[#]', 'live_reminder')
WHERE channel = 'push' AND enabled = 1
  AND NOT EXISTS (SELECT 1 FROM json_each(account_channels.events) AS e WHERE e.value = 'live_reminder');

COMMIT;
PRAGMA foreign_key_check;
PRAGMA foreign_keys=ON;
