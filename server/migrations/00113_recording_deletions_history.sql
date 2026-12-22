-- TV recordings («Aufnahmen»), package 4c of concept 32 (sections 6.6, 12, 15 and 16): the delete list,
-- the history for the statistics, and the inbox and the channel deliveries learn the two kinds of a
-- recording that ended badly. Times are Unix milliseconds in UTC. Package recording is the only reader
-- and writer of the two new tables (store/recordingq); package notify owns notifications and
-- deliveries.
--
-- recording_deletions: the delete list (K32-T-18). Deleting a recording or an account puts the place
-- of every recording that was written into a store on this list, in the transaction that marks the
-- recording «wird gelöscht» or deletes the account; the server then removes exactly the two files of
-- the recording and its folder when empty, and only then the row of the recording and the entry.
--
--   * store_id: the store the files lie in; only a folder whose marker carries it is ever touched.
--   * rel_path: the whole path relative to the recording folder, accounts/<account key>/<recording
--     key> for a recording (kind recording) or accounts/<account key> for the folder of a deleted
--     account (kind account), so the entry is enough after the account and its key are gone.
--   * sandbox_origin: the mode the entry was made in; an entry of the other mode stays untouched
--     (section 17.2).
--
-- recording_history: one row per recording that recorded or failed (K32-T-51, section 16.2), without a
-- title and without a profile. It hangs on no recording: when a recording is deleted the row stays and
-- gets deleted_at; recording_id is emptied when the row of the recording goes (trigger), so a row id
-- that SQLite hands out again never finds an old row. It goes with the account; the server removes
-- rows older than 400 days (section 16.4). played_ms is filled by package 5b.
--
-- notifications: kind adds recording_failed and recording_incomplete (section 15), each with its
-- recording (recording_id, gone with the recording); the dedupe key is 'recording:<id>:<kind>'. The
-- CHECK constraints keep: a new episode has an item and no wish, a wish kind has its wish, a recording
-- kind has its recording. deliveries: event adds recording_failed and recording_incomplete. Both
-- tables carry their kinds in a CHECK constraint, which SQLite cannot change, so both are rebuilt after
-- the template; every row is copied. The channel lists of the accounts (account_channels.events) are
-- not touched: no existing choice of an account changes.

-- +goose Up
-- +goose NO TRANSACTION
PRAGMA foreign_keys=OFF;
BEGIN;

CREATE TABLE recording_deletions (
    id             INTEGER PRIMARY KEY AUTOINCREMENT,
    kind           TEXT    NOT NULL CHECK (kind IN ('recording', 'account')),
    store_id       TEXT    NOT NULL CHECK (length(store_id) = 26),
    rel_path       TEXT    NOT NULL CHECK (length(rel_path) BETWEEN 1 AND 255),
    sandbox_origin INTEGER NOT NULL CHECK (sandbox_origin IN (0, 1)),
    created_at     INTEGER NOT NULL,
    UNIQUE (store_id, rel_path)
) STRICT;

CREATE TABLE recording_history (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    account_id   INTEGER NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
    recording_id INTEGER UNIQUE,
    channel_id   INTEGER REFERENCES live_channels (id) ON DELETE SET NULL,
    channel_name TEXT    NOT NULL CHECK (length(channel_name) BETWEEN 1 AND 100),
    kind         TEXT    NOT NULL CHECK (kind IN ('single', 'instant', 'series')),
    outcome      TEXT    CHECK (outcome IS NULL OR outcome IN ('completed', 'incomplete', 'failed', 'cancelled')),
    reason       TEXT    CHECK (reason IS NULL OR length(reason) BETWEEN 1 AND 64),
    started_at   INTEGER,
    ended_at     INTEGER,
    duration_ms  INTEGER NOT NULL DEFAULT 0 CHECK (duration_ms >= 0),
    bytes        INTEGER NOT NULL DEFAULT 0 CHECK (bytes >= 0),
    played_ms    INTEGER NOT NULL DEFAULT 0 CHECK (played_ms >= 0),
    deleted_at   INTEGER,
    created_at   INTEGER NOT NULL,
    updated_at   INTEGER NOT NULL
) STRICT;

CREATE INDEX recording_history_account ON recording_history (account_id);
CREATE INDEX recording_history_ended ON recording_history (ended_at);
CREATE INDEX recording_history_channel ON recording_history (channel_id);

-- +goose StatementBegin
CREATE TRIGGER recordings_gone_from_history AFTER DELETE ON recordings
BEGIN
    DELETE FROM recording_history WHERE recording_id = OLD.id AND outcome IS NULL;
    UPDATE recording_history SET recording_id = NULL WHERE recording_id = OLD.id;
END;
-- +goose StatementEnd

CREATE TABLE notifications_new (
    id           INTEGER PRIMARY KEY,
    profile_id   INTEGER NOT NULL REFERENCES profiles(id) ON DELETE CASCADE,
    kind         TEXT    NOT NULL CHECK (kind IN ('new_episode', 'wish_available', 'wish_season_available',
                                                  'wish_approved', 'wish_declined', 'wish_failed',
                                                  'recording_failed', 'recording_incomplete')),
    item_id      TEXT    REFERENCES items(id) ON DELETE CASCADE,
    parent_id    TEXT    REFERENCES items(id) ON DELETE SET NULL,
    wish_id      INTEGER REFERENCES wishes(id) ON DELETE CASCADE,
    dedupe_key   TEXT    NOT NULL CHECK (dedupe_key <> ''),
    created_at   INTEGER NOT NULL,
    read_at      INTEGER,
    recording_id INTEGER REFERENCES recordings(id) ON DELETE CASCADE,
    UNIQUE (profile_id, dedupe_key),
    CHECK (kind IN ('new_episode', 'recording_failed', 'recording_incomplete') OR wish_id IS NOT NULL),
    CHECK (kind <> 'new_episode' OR (item_id IS NOT NULL AND wish_id IS NULL)),
    CHECK (kind NOT IN ('recording_failed', 'recording_incomplete')
           OR (recording_id IS NOT NULL AND item_id IS NULL AND wish_id IS NULL)),
    CHECK (kind IN ('recording_failed', 'recording_incomplete') OR recording_id IS NULL),
    CHECK (item_id IS NOT NULL OR wish_id IS NOT NULL OR recording_id IS NOT NULL)
) STRICT;

INSERT INTO notifications_new (id, profile_id, kind, item_id, parent_id, wish_id, dedupe_key, created_at, read_at)
SELECT id, profile_id, kind, item_id, parent_id, wish_id, dedupe_key, created_at, read_at
FROM notifications;

DROP TABLE notifications;
ALTER TABLE notifications_new RENAME TO notifications;

CREATE INDEX notifications_inbox ON notifications (profile_id, created_at DESC, id DESC);
CREATE INDEX notifications_unread ON notifications (profile_id, read_at);
CREATE INDEX notifications_item ON notifications (item_id);
CREATE INDEX notifications_parent ON notifications (parent_id);
CREATE INDEX notifications_wish ON notifications (wish_id);
CREATE INDEX notifications_recording ON notifications (recording_id);

CREATE TABLE deliveries_new (
    id         INTEGER PRIMARY KEY,
    account_id INTEGER NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    profile_id INTEGER REFERENCES profiles(id) ON DELETE SET NULL,
    channel    TEXT    NOT NULL CHECK (channel IN ('email', 'push', 'telegram')),
    event      TEXT    NOT NULL CHECK (event IN ('new_content', 'errors', 'invitations', 'announcements',
                                                 'wish_available', 'wish_status', 'wish_review',
                                                 'device_linked', 'recording_failed', 'recording_incomplete')),
    source     TEXT,
    subject    TEXT    NOT NULL,
    body       TEXT    NOT NULL,
    link       TEXT,
    state      TEXT    NOT NULL DEFAULT 'queued' CHECK (state IN ('queued', 'sent', 'failed', 'skipped')),
    attempts   INTEGER NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    last_error TEXT,
    created_at INTEGER NOT NULL,
    sent_at    INTEGER,
    pushed_to  TEXT CHECK (pushed_to IS NULL OR json_valid(pushed_to))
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

COMMIT;
PRAGMA foreign_key_check;
PRAGMA foreign_keys=ON;
