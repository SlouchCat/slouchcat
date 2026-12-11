-- Live TV («Fernsehen»), packages 2 to 8 of concept 31 (sections 5.6, 5.9, 8.6, 9, 10 and 13): the
-- sources and channels get the columns of the later packages. Both tables are rebuilt because SQLite
-- cannot change a CHECK or make a column nullable; every row and its id stay.
--
-- live_sources
--   * kind: stream (a single HTTP or HLS address), multicast (a single udp:// or rtp:// stream),
--     list (M3U by address or from a file), xtream (a login), guide (programme data, XMLTV).
--   * address_enc is NULL only for a list from a file (origin is '' then). For xtream it is the
--     server address as typed; user and password are xtream_user_enc and xtream_pass_enc. Every
--     value that carries credentials is stored encrypted (K31-S-01).
--   * user_agent NULL = the default Slouchcat/<version>; slots NULL = the default of the kind (HTTP
--     and HLS 1, multicast 8, xtream max_connections); shares_slots_with names the source whose
--     slots this one shares (the same login); lock_ms is the learned or set lock time after a closed
--     connection (0 to 30 s); only_home is «Nur im Heimnetz»; disabled_groups is a JSON array of
--     group names that do not come in.
--   * derived_from: a guide source that follows the url-tvg of a list or the xmltv.php of a login;
--     it goes with that source. guide_timezone is the IANA zone for programme times without one.
--   * sync_at, sync_result: the last sync of a list or a login (or the last load of a guide), with
--     fetch_etag and fetch_last_modified for a conditional fetch.
--   * xtream_*: the state of a login from player_api.php.
--
-- live_channels
--   * name is the name from the source, own_name the administrator's (NULL = the source's).
--   * number is unique across all sources. The index is partial so a swap of two numbers can park
--     one of them on NULL inside its transaction; the service always gives a number. Backfill: the
--     existing channels get 1, 2, … by name, then id (the order of package 1).
--   * tvg_id, tvg_name, group_title, logo_url_enc, http_user_agent, http_referrer from the list
--     (section 9.2); logo_state and logo_hash for the logo the server fetches itself (S-05).
--   * keep_warm; the guide mapping epg_source_id + epg_channel_id with epg_mode (id, name, manual,
--     none, stale; manual without a channel is «Keine» by hand); formats is the JSON array learned at
--     the first reception; missing_since while a sync no longer lists the channel; unplayable the
--     reason it cannot play here.

-- +goose Up
-- +goose NO TRANSACTION
PRAGMA foreign_keys=OFF;
BEGIN;

CREATE TABLE live_sources_new (
    id                  INTEGER PRIMARY KEY,
    kind                TEXT    NOT NULL CHECK (kind IN ('stream', 'multicast', 'list', 'xtream', 'guide')),
    name                TEXT    NOT NULL CHECK (length(name) BETWEEN 1 AND 100),
    address_enc         TEXT,
    origin              TEXT    NOT NULL,
    xtream_user_enc     TEXT,
    xtream_pass_enc     TEXT,
    user_agent          TEXT    CHECK (user_agent IS NULL OR length(user_agent) BETWEEN 1 AND 256),
    slots               INTEGER CHECK (slots IS NULL OR slots BETWEEN 1 AND 64),
    shares_slots_with   INTEGER REFERENCES live_sources (id) ON DELETE SET NULL,
    lock_ms             INTEGER NOT NULL DEFAULT 0 CHECK (lock_ms BETWEEN 0 AND 30000),
    only_home           INTEGER NOT NULL DEFAULT 0 CHECK (only_home IN (0, 1)),
    disabled_groups     TEXT    NOT NULL DEFAULT '[]' CHECK (json_valid(disabled_groups) AND json_type(disabled_groups) = 'array'),
    derived_from        INTEGER REFERENCES live_sources (id) ON DELETE CASCADE,
    guide_timezone      TEXT    CHECK (guide_timezone IS NULL OR length(guide_timezone) BETWEEN 1 AND 64),
    sync_at             INTEGER,
    sync_result         TEXT    CHECK (sync_result IS NULL OR sync_result IN ('ok', 'unchanged', 'refused', 'failed')),
    fetch_etag          TEXT,
    fetch_last_modified TEXT,
    xtream_status       TEXT    CHECK (xtream_status IS NULL OR xtream_status IN ('active', 'login_failed', 'expired', 'unknown')),
    xtream_expires_at   INTEGER,
    xtream_max_conn     INTEGER CHECK (xtream_max_conn IS NULL OR xtream_max_conn >= 0),
    xtream_active_cons  INTEGER CHECK (xtream_active_cons IS NULL OR xtream_active_cons >= 0),
    xtream_http_only    INTEGER NOT NULL DEFAULT 0 CHECK (xtream_http_only IN (0, 1)),
    created_at          INTEGER NOT NULL,
    updated_at          INTEGER NOT NULL,
    -- Only a list may come from a file; a source from a file has no origin.
    CHECK (address_enc IS NOT NULL OR (kind = 'list' AND origin = '')),
    -- A login has its user and password, no other kind has them.
    CHECK (CASE WHEN kind = 'xtream' THEN xtream_user_enc IS NOT NULL AND xtream_pass_enc IS NOT NULL
                ELSE xtream_user_enc IS NULL AND xtream_pass_enc IS NULL END),
    CHECK (derived_from IS NULL OR (kind = 'guide' AND derived_from <> id)),
    CHECK (shares_slots_with IS NULL OR shares_slots_with <> id)
) STRICT;

INSERT INTO live_sources_new (id, kind, name, address_enc, origin, created_at, updated_at)
SELECT id, kind, name, address_enc, origin, created_at, updated_at FROM live_sources;

CREATE TABLE live_channels_new (
    id              INTEGER PRIMARY KEY,
    source_id       INTEGER NOT NULL REFERENCES live_sources (id) ON DELETE CASCADE,
    -- Stable key within the source: 'stream' for the one channel of a single address, the
    -- stream_id of a login, the tvg-id of a list if it is unique there, else name and group.
    source_key      TEXT    NOT NULL,
    name            TEXT    NOT NULL CHECK (length(name) BETWEEN 1 AND 100),
    own_name        TEXT    CHECK (own_name IS NULL OR length(own_name) BETWEEN 1 AND 100),
    number          INTEGER CHECK (number IS NULL OR number BETWEEN 1 AND 99999),
    group_title     TEXT    CHECK (group_title IS NULL OR length(group_title) BETWEEN 1 AND 100),
    tvg_id          TEXT,
    tvg_name        TEXT,
    logo_url_enc    TEXT,
    logo_state      TEXT    NOT NULL DEFAULT 'none' CHECK (logo_state IN ('none', 'pending', 'ok', 'failed')),
    logo_hash       TEXT,
    http_user_agent TEXT,
    http_referrer   TEXT,
    stream_url_enc  TEXT    NOT NULL,
    enabled         INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1)),
    keep_warm       INTEGER NOT NULL DEFAULT 0 CHECK (keep_warm IN (0, 1)),
    epg_source_id   INTEGER REFERENCES live_sources (id) ON DELETE SET NULL,
    epg_channel_id  TEXT,
    epg_mode        TEXT    NOT NULL DEFAULT 'none' CHECK (epg_mode IN ('id', 'name', 'manual', 'none', 'stale')),
    formats         TEXT    CHECK (formats IS NULL OR (json_valid(formats) AND json_type(formats) = 'array')),
    missing_since   INTEGER,
    unplayable      TEXT    CHECK (unplayable IS NULL OR unplayable IN ('encrypted', 'drm', 'not_mpegts', 'separate_audio', 'encrypted_hls')),
    created_at      INTEGER NOT NULL,
    UNIQUE (source_id, source_key)
) STRICT;

INSERT INTO live_channels_new (id, source_id, source_key, name, number, stream_url_enc, enabled, created_at)
SELECT id, source_id, source_key, name, row_number() OVER (ORDER BY name, id), stream_url_enc, enabled, created_at
FROM live_channels;

DROP TABLE live_channels;
DROP TABLE live_sources;
ALTER TABLE live_sources_new RENAME TO live_sources;
ALTER TABLE live_channels_new RENAME TO live_channels;

CREATE UNIQUE INDEX live_channels_number ON live_channels (number) WHERE number IS NOT NULL;
CREATE INDEX live_channels_epg ON live_channels (epg_source_id) WHERE epg_source_id IS NOT NULL;
CREATE INDEX live_sources_derived ON live_sources (derived_from) WHERE derived_from IS NOT NULL;

COMMIT;
PRAGMA foreign_key_check;
PRAGMA foreign_keys=ON;
