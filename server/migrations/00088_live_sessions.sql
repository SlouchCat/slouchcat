-- Live TV, stage 1a (concept 28, 07-datenmodell.md sections 3.6 and 3.8): the data of the profiles
-- (favourites, recently watched) and what a live session leaves behind (the session row, the
-- channels it showed, the watch time per quarter hour) plus the diagnosis events of the last seven
-- days. Everything else of a session lives in memory (04 T-22). recording_id of live_sessions comes
-- with stage 5.
--
--   live_favorites       favourite channels per profile in their own order (DR-14); a channel never
--                        takes its favourites along, they reappear with the channel (DR-16)
--   live_recent_channels «Zuletzt gesehen», the last 20 per profile (the service keeps the limit)
--   live_sessions        a live session (T-9): one profile on one device, switching is inside it;
--                        kind recording is in the list now so stage 5 needs no rebuild (07 1.4)
--   live_session_tunes   a channel shown in a session, written with the first delivered segment
--   live_watch_time      watch time per profile and quarter hour (daily limit, statistics without
--                        channels; pattern radio_listen_time)
--   live_stream_events   diagnosis protocol, open kinds; plain numbers without foreign keys (RD-04,
--                        S-10), never account, profile, title, address or credentials
--
-- Every child column of a foreign key leads an index (RD-04). Times are Unix milliseconds (UTC).

-- +goose Up
-- +goose NO TRANSACTION
PRAGMA foreign_keys=OFF;
BEGIN;

CREATE TABLE live_favorites (
    profile_id INTEGER NOT NULL REFERENCES profiles (id) ON DELETE CASCADE,
    channel_id INTEGER NOT NULL REFERENCES live_channels (id),
    position   INTEGER NOT NULL CHECK (position >= 0),
    created_at INTEGER NOT NULL,
    PRIMARY KEY (profile_id, channel_id)
) STRICT, WITHOUT ROWID;
CREATE INDEX live_favorites_channel ON live_favorites (channel_id);

CREATE TABLE live_recent_channels (
    profile_id INTEGER NOT NULL REFERENCES profiles (id) ON DELETE CASCADE,
    channel_id INTEGER NOT NULL REFERENCES live_channels (id),
    watched_at INTEGER NOT NULL,
    PRIMARY KEY (profile_id, channel_id)
) STRICT, WITHOUT ROWID;
CREATE INDEX live_recent_channels_profile ON live_recent_channels (profile_id, watched_at DESC);
CREATE INDEX live_recent_channels_channel ON live_recent_channels (channel_id);

-- session_id SET NULL, not CASCADE: expired sign-ins are deleted, the row stays 14 days (RD-12).
-- device_id comes from the sign-in, never from the request (RT-11).
CREATE TABLE live_sessions (
    id           TEXT    PRIMARY KEY CHECK (length(id) = 26),
    session_id   INTEGER REFERENCES sessions (id) ON DELETE SET NULL,
    account_id   INTEGER NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
    profile_id   INTEGER NOT NULL REFERENCES profiles (id) ON DELETE CASCADE,
    device_id    TEXT    CHECK (device_id IS NULL OR length(device_id) <= 64),
    kind         TEXT    NOT NULL CHECK (kind IN ('live', 'recording')),
    channel_id   INTEGER REFERENCES live_channels (id),
    tune_seq     INTEGER NOT NULL DEFAULT 0 CHECK (tune_seq >= 0),
    started_at   INTEGER NOT NULL,
    last_seen_at INTEGER NOT NULL,
    ended_at     INTEGER,
    ended_by     TEXT    CHECK (ended_by IS NULL OR ended_by IN (
                     'client', 'logout', 'revoked', 'limit', 'watch_limit', 'admin', 'expired',
                     'channel', 'source', 'paused', 'idle', 'restart', 'shutdown')),
    CHECK ((ended_at IS NULL) = (ended_by IS NULL))
) STRICT;
CREATE INDEX live_sessions_profile ON live_sessions (profile_id, ended_at);
CREATE INDEX live_sessions_account ON live_sessions (account_id, ended_at);
CREATE INDEX live_sessions_session ON live_sessions (session_id) WHERE session_id IS NOT NULL;
CREATE INDEX live_sessions_channel ON live_sessions (channel_id) WHERE channel_id IS NOT NULL;
CREATE INDEX live_sessions_ended ON live_sessions (ended_at) WHERE ended_at IS NOT NULL;

CREATE TABLE live_session_tunes (
    session_id TEXT    NOT NULL REFERENCES live_sessions (id) ON DELETE CASCADE,
    seq        INTEGER NOT NULL CHECK (seq >= 1),
    channel_id INTEGER NOT NULL REFERENCES live_channels (id),
    shown_at   INTEGER NOT NULL,
    ended_at   INTEGER,
    PRIMARY KEY (session_id, seq)
) STRICT, WITHOUT ROWID;
CREATE INDEX live_session_tunes_channel ON live_session_tunes (channel_id, shown_at);

-- quarter = server milliseconds / 900000
CREATE TABLE live_watch_time (
    profile_id INTEGER NOT NULL REFERENCES profiles (id) ON DELETE CASCADE,
    quarter    INTEGER NOT NULL,
    played_ms  INTEGER NOT NULL CHECK (played_ms BETWEEN 0 AND 900000),
    PRIMARY KEY (profile_id, quarter)
) STRICT, WITHOUT ROWID;

CREATE TABLE live_stream_events (
    id         INTEGER PRIMARY KEY,
    at         INTEGER NOT NULL,
    channel_id INTEGER,
    stream_id  INTEGER,
    source_id  INTEGER,
    kind       TEXT    NOT NULL CHECK (kind <> '' AND kind NOT GLOB '*[^a-z_]*'),
    code       TEXT    CHECK (code IS NULL OR code NOT GLOB '*[^a-z0-9_]*'),
    detail     TEXT    CHECK (detail IS NULL OR json_valid(detail))
) STRICT;
CREATE INDEX live_stream_events_at ON live_stream_events (at);
CREATE INDEX live_stream_events_channel ON live_stream_events (channel_id, at);

COMMIT;
PRAGMA foreign_key_check;
PRAGMA foreign_keys=ON;
