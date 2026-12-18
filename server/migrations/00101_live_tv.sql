-- Live TV («Fernsehen»), package 1 of concept 31 (sections 5.9 and 14, ADR 0059): the right to watch
-- on the account (set by an administrator), on the profile (set by the primary profile) and on the
-- invitation (goes to the new account); the sources of the kind «single address» with their one
-- channel; the watch time per quarter hour.
--
-- The numbers 00087 to 00100 belonged to the discarded concept 28 and stay used: a database that ever
-- ran them must not take this file for one of them.
--
-- ALTER TABLE ... ADD COLUMN with a constant default and a CHECK is enough (like 00067): no rebuild of
-- accounts and profiles, so visible_items and the triggers on both tables stay as they are.
--
--   * Effective is accounts.live_tv = 1 AND profiles.live_tv = 1.
--   * Backfill (section 14): the owner and every administrator on, every other account off; profiles
--     without an age limit (the lower of the profile's and the account's rating is 18) on, profiles
--     with one off; invitations off. TV has no age ratings, so the right does not follow max_rating:
--     no trigger, and the primary profile may switch it on for a child profile.
--   * live_sources.kind allows only 'stream' (a single address). The kinds of later packages (list,
--     Xtream, guide file) widen the CHECK with a rebuild after the template; no value is kept in store.
--   * Addresses are stored only encrypted (secrets.Keyring.Encrypt, K31-S-01); origin is
--     scheme://host[:port] for the administration, without user, password, path and query.
--   * live_watch_time has the shape of radio_listen_time: the watch time of a profile per quarter hour
--     of server time (quarter = Unix ms / 900000), at most 15 minutes each.
--
-- Deferred to later packages (not in package 1): live_grants (2), live_epg_channels and
-- live_programmes (6), live_favorites (3/8); on live_sources the user agent, the shared login, the
-- reception slots, the lock time, «only at home», the sync state and the Xtream state (3, 5, 8); on
-- live_channels the own name, number, group, logo, keep-warm, guide mapping, learned formats and
-- «missing since» (3, 4, 6).

-- +goose Up
-- +goose NO TRANSACTION
PRAGMA foreign_keys=OFF;
BEGIN;

ALTER TABLE accounts ADD COLUMN live_tv INTEGER NOT NULL DEFAULT 0 CHECK (live_tv IN (0, 1));
ALTER TABLE profiles ADD COLUMN live_tv INTEGER NOT NULL DEFAULT 0 CHECK (live_tv IN (0, 1));
ALTER TABLE invitations ADD COLUMN live_tv INTEGER NOT NULL DEFAULT 0 CHECK (live_tv IN (0, 1));

-- Owner and administrators on, other accounts off.
UPDATE accounts SET live_tv = 1 WHERE role = 'admin';
-- Profiles without an age limit on, with one off; switchable afterwards.
UPDATE profiles SET live_tv = (
    SELECT min(profiles.max_rating, a.max_rating) >= 18 FROM accounts AS a WHERE a.id = profiles.account_id);
-- Invitations stay off (the column default).

CREATE TABLE live_sources (
    id          INTEGER PRIMARY KEY,
    kind        TEXT    NOT NULL CHECK (kind IN ('stream')),
    name        TEXT    NOT NULL CHECK (length(name) BETWEEN 1 AND 100),
    address_enc TEXT    NOT NULL,
    origin      TEXT    NOT NULL,
    created_at  INTEGER NOT NULL,
    updated_at  INTEGER NOT NULL
) STRICT;

CREATE TABLE live_channels (
    id             INTEGER PRIMARY KEY,
    source_id      INTEGER NOT NULL REFERENCES live_sources (id) ON DELETE CASCADE,
    -- Stable key within the source; 'stream' for the one channel of a single address.
    source_key     TEXT    NOT NULL,
    name           TEXT    NOT NULL CHECK (length(name) BETWEEN 1 AND 100),
    stream_url_enc TEXT    NOT NULL,
    enabled        INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1)),
    created_at     INTEGER NOT NULL,
    UNIQUE (source_id, source_key)
) STRICT;

CREATE TABLE live_watch_time (
    profile_id INTEGER NOT NULL REFERENCES profiles (id) ON DELETE CASCADE,
    quarter    INTEGER NOT NULL,
    played_ms  INTEGER NOT NULL CHECK (played_ms BETWEEN 0 AND 900000),
    PRIMARY KEY (profile_id, quarter)
) STRICT, WITHOUT ROWID;

COMMIT;
PRAGMA foreign_key_check;
PRAGMA foreign_keys=ON;
