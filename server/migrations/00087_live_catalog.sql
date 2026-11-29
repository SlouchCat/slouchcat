-- Live TV, stage 1a (concept 28, 07-datenmodell.md sections 3.1 to 3.3 and 11.2): the settings, the
-- sources of the administrator and the channels with their source entries, and the view every
-- viewer query on channels reads. Columns of later stages (strategy, schedules, preloading, home
-- network, automatic refresh, held lists) come with their stage; only closed value lists already
-- name the values of later stages where the table would otherwise need a rebuild (07 1.4).
--
--   live_config              one row (id 1) with the global settings of stage 1a (04 section 14)
--   live_sources             a source: M3U address, M3U file, Xtream or single stream
--   live_source_headers      own request headers of a source; names in clear, values encrypted
--   live_source_origins      the fixed origins that may receive credentials and headers (T-28)
--   live_source_imports      an import run of a source, or the preview of a test (outcome preview)
--   live_source_import_items the entries of the last run per source and of previews
--   live_channels            the channel with its stable id; rows are never deleted, only marked
--   live_channel_locks       fields the administrator maintained by hand (the import keeps them)
--   live_channel_categories  categories from the fixed list (E-28-18 (a))
--   live_channel_streams     a source entry of a channel, ordered by (rank, id)
--   live_visible_channels    the channels a profile sees: enabled, not missing, not deleted
--
-- Secrets (07 section 6): every *_enc column holds 'v<n>:<base64url>' from secrets.Keyring.Encrypt;
-- a backup without secrets writes the placeholder 'v0:' («Zugang fehlt», RD-08), so every CHECK
-- below accepts v0, v1 and v2 and a stripped copy keeps its rules.
--
-- Every child column of a foreign key leads an index without a condition on another column
-- (RD-04): deleting a source or marking a channel never scans a child table. live_config is the
-- one-row exception. Times are Unix milliseconds (UTC).

-- +goose Up
-- +goose NO TRANSACTION
PRAGMA foreign_keys=OFF;
BEGIN;

CREATE TABLE live_config (
    id                  INTEGER PRIMARY KEY CHECK (id = 1),
    max_ingests         INTEGER NOT NULL DEFAULT 8 CHECK (max_ingests BETWEEN 1 AND 200),
    -- NULL: an eighth of the memory, at most 512 MB (04 14.3)
    ring_budget_mb      INTEGER CHECK (ring_budget_mb IS NULL OR ring_budget_mb BETWEEN 64 AND 8192),
    -- grace only when a viewer leaves on his own; otherwise 0 (04 14.1)
    grace_seconds       INTEGER NOT NULL DEFAULT 30 CHECK (grace_seconds BETWEEN 15 AND 300),
    max_sessions        INTEGER NOT NULL DEFAULT 20 CHECK (max_sessions BETWEEN 1 AND 200),
    transcode_share_pct INTEGER NOT NULL DEFAULT 50 CHECK (transcode_share_pct BETWEEN 0 AND 100),
    alert_after_minutes INTEGER NOT NULL DEFAULT 10 CHECK (alert_after_minutes IN (5, 10, 15, 30, 60)),
    alert_used_only     INTEGER NOT NULL DEFAULT 1 CHECK (alert_used_only IN (0, 1)),
    updated_at          INTEGER NOT NULL
) STRICT;

-- The constant updated_at keeps a fresh database byte for byte the same (like radio_config).
INSERT INTO live_config (id, updated_at) VALUES (1, 0);

CREATE TABLE live_sources (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    kind            TEXT    NOT NULL CHECK (kind IN ('m3u_url', 'm3u_file', 'xtream', 'single')),
    name            TEXT    NOT NULL CHECK (length(name) BETWEEN 1 AND 200),
    enabled         INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1)),
    url_enc         TEXT    CHECK (url_enc IS NULL OR url_enc GLOB 'v[0-9]*:*'),
    site            TEXT    CHECK (site IS NULL OR length(site) <= 300),
    username_enc    TEXT    CHECK (username_enc IS NULL OR username_enc GLOB 'v[0-9]*:*'),
    password_enc    TEXT    CHECK (password_enc IS NULL OR password_enc GLOB 'v[0-9]*:*'),
    user_agent_enc  TEXT    CHECK (user_agent_enc IS NULL OR user_agent_enc GLOB 'v[0-9]*:*'),
    file_sha256     TEXT    CHECK (file_sha256 IS NULL OR length(file_sha256) = 64),
    etag            TEXT,
    last_modified   TEXT,
    content_sha256  TEXT    CHECK (content_sha256 IS NULL OR length(content_sha256) = 64),
    new_enabled     INTEGER NOT NULL DEFAULT 1 CHECK (new_enabled IN (0, 1)),
    take_groups     INTEGER NOT NULL DEFAULT 1 CHECK (take_groups IN (0, 1)),
    take_numbers    INTEGER NOT NULL DEFAULT 1 CHECK (take_numbers IN (0, 1)),
    -- held: stage 1b (held incomplete list); in the list now so the table needs no rebuild
    import_state    TEXT    NOT NULL DEFAULT 'never'
                    CHECK (import_state IN ('never', 'running', 'ok', 'unchanged', 'failed', 'held')),
    import_error    TEXT    CHECK (import_error IS NULL OR import_error NOT GLOB '*[^a-z0-9_]*'),
    last_import_at  INTEGER,
    last_success_at INTEGER,
    -- «Zugang prüfen» is a quarantine: access_retry_at is the next attempt (04 5.3, 14.1)
    access_state    TEXT    NOT NULL DEFAULT 'ok' CHECK (access_state IN ('ok', 'check')),
    access_since    INTEGER,
    access_retry_at INTEGER,
    -- +1 with every change of address, credentials, headers or origins, in the same transaction
    rules_rev       INTEGER NOT NULL DEFAULT 1 CHECK (rules_rev >= 1),
    host_mismatch   INTEGER NOT NULL DEFAULT 0 CHECK (host_mismatch IN (0, 1)),
    created_at      INTEGER NOT NULL,
    updated_at      INTEGER NOT NULL,
    CHECK ((kind = 'm3u_file') = (url_enc IS NULL)),
    CHECK ((kind = 'm3u_file') = (file_sha256 IS NOT NULL)),
    CHECK ((username_enc IS NULL) = (password_enc IS NULL)),
    CHECK (kind <> 'xtream' OR username_enc IS NOT NULL),
    CHECK ((access_state IS 'check') = (access_retry_at IS NOT NULL))
) STRICT;

CREATE TABLE live_source_headers (
    source_id INTEGER NOT NULL REFERENCES live_sources (id) ON DELETE CASCADE,
    name      TEXT    NOT NULL COLLATE NOCASE
              CHECK (length(name) BETWEEN 1 AND 64 AND name NOT GLOB '*[^A-Za-z0-9-]*'),
    value_enc TEXT    NOT NULL CHECK (value_enc GLOB 'v[0-9]*:*'),
    position  INTEGER NOT NULL CHECK (position >= 0),
    PRIMARY KEY (source_id, name)
) STRICT, WITHOUT ROWID;

CREATE TABLE live_source_origins (
    source_id  INTEGER NOT NULL REFERENCES live_sources (id) ON DELETE CASCADE,
    origin     TEXT    NOT NULL CHECK (origin GLOB 'http*://*' AND length(origin) <= 300),
    added_by   TEXT    NOT NULL CHECK (added_by IN ('default', 'admin')),
    created_at INTEGER NOT NULL,
    PRIMARY KEY (source_id, origin)
) STRICT, WITHOUT ROWID;

-- A preview of a source not saved yet has no source_id. trigger schedule and apply_held, outcome
-- held: stage 1b, in the lists now so the table needs no rebuild.
CREATE TABLE live_source_imports (
    id           INTEGER PRIMARY KEY,
    source_id    INTEGER REFERENCES live_sources (id) ON DELETE CASCADE,
    trigger      TEXT    NOT NULL CHECK (trigger IN ('schedule', 'manual', 'create', 'upload', 'apply_held', 'test')),
    started_at   INTEGER NOT NULL,
    finished_at  INTEGER,
    outcome      TEXT    NOT NULL CHECK (outcome IN ('running', 'ok', 'unchanged', 'failed', 'held', 'preview')),
    entries_seen INTEGER,
    -- new, changed, missing, duplicates, faulty, unchanged, blocked_local, drm, vod_skipped
    counters     TEXT    NOT NULL DEFAULT '{}' CHECK (json_valid(counters)),
    error        TEXT    CHECK (error IS NULL OR error NOT GLOB '*[^a-z0-9_]*'),
    error_line   INTEGER,
    CHECK (source_id IS NOT NULL OR outcome = 'preview')
) STRICT;
CREATE INDEX live_source_imports_source ON live_source_imports (source_id, started_at DESC);
CREATE INDEX live_source_imports_preview ON live_source_imports (started_at) WHERE outcome = 'preview';

CREATE TABLE live_channels (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    name          TEXT    NOT NULL CHECK (length(name) BETWEEN 1 AND 200),
    name_norm     TEXT    NOT NULL,
    sort_key      TEXT    NOT NULL,
    number        INTEGER CHECK (number IS NULL OR number BETWEEN 1 AND 9999),
    country       TEXT    CHECK (country IS NULL OR length(country) = 2),
    language      TEXT    CHECK (language IS NULL OR length(language) BETWEEN 2 AND 3),
    enabled       INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1)),
    disabled_at   INTEGER,
    missing_since INTEGER,
    deleted_at    INTEGER,
    -- only information for the diagnosis, no foreign key (S-8)
    merged_into   INTEGER,
    no_audio      INTEGER NOT NULL DEFAULT 0 CHECK (no_audio IN (0, 1)),
    no_video      INTEGER NOT NULL DEFAULT 0 CHECK (no_video IN (0, 1)),
    logo_mode     TEXT    NOT NULL DEFAULT 'source' CHECK (logo_mode IN ('source', 'url', 'upload')),
    logo_url_enc  TEXT    CHECK (logo_url_enc IS NULL OR logo_url_enc GLOB 'v[0-9]*:*'),
    logo_state    TEXT    NOT NULL DEFAULT 'none' CHECK (logo_state IN ('none', 'queued', 'ok', 'failed')),
    logo_hash     TEXT,
    logo_tried_at INTEGER,
    bitrate_kbps  INTEGER CHECK (bitrate_kbps IS NULL OR bitrate_kbps > 0),
    created_at    INTEGER NOT NULL,
    updated_at    INTEGER NOT NULL,
    CHECK (merged_into IS NULL OR deleted_at IS NOT NULL),
    CHECK ((logo_mode IS 'url') = (logo_url_enc IS NOT NULL)),
    CHECK (deleted_at IS NULL OR (number IS NULL AND enabled = 0)),
    CHECK ((enabled = 0) = (disabled_at IS NOT NULL))
) STRICT;
CREATE UNIQUE INDEX live_channels_number ON live_channels (number) WHERE number IS NOT NULL;
CREATE INDEX live_channels_order ON live_channels (number, sort_key) WHERE deleted_at IS NULL;
CREATE INDEX live_channels_norm ON live_channels (name_norm) WHERE deleted_at IS NULL;

CREATE TABLE live_channel_locks (
    channel_id INTEGER NOT NULL REFERENCES live_channels (id),
    field      TEXT    NOT NULL CHECK (field IN ('name', 'logo', 'number', 'country', 'language',
                                                 'categories', 'groups', 'streams')),
    locked_at  INTEGER NOT NULL,
    PRIMARY KEY (channel_id, field)
) STRICT, WITHOUT ROWID;

CREATE TABLE live_channel_categories (
    channel_id INTEGER NOT NULL REFERENCES live_channels (id),
    category   TEXT    NOT NULL CHECK (category IN ('general', 'news', 'sports', 'movies_series',
                                                    'documentary', 'kids', 'music', 'culture',
                                                    'regional', 'entertainment', 'other')),
    PRIMARY KEY (channel_id, category)
) STRICT, WITHOUT ROWID;
CREATE INDEX live_channel_categories_category ON live_channel_categories (category, channel_id);

-- scheme udp and rtp come with stage H, rtsp and rtmp with stage L, format dash with stage W; the
-- values are in the lists now so the table needs no rebuild (07 1.4).
CREATE TABLE live_channel_streams (
    id                  INTEGER PRIMARY KEY AUTOINCREMENT,
    channel_id          INTEGER NOT NULL REFERENCES live_channels (id),
    source_id           INTEGER NOT NULL REFERENCES live_sources (id) ON DELETE CASCADE,
    rank                INTEGER NOT NULL CHECK (rank >= 1),
    xtream_stream_id    INTEGER CHECK (xtream_stream_id IS NULL OR xtream_stream_id > 0),
    tvg_id              TEXT    CHECK (tvg_id IS NULL OR length(tvg_id) BETWEEN 1 AND 200),
    -- HMAC-SHA256 (key «live-url-fp») of the normalised address without credentials
    url_fp              TEXT    CHECK (url_fp IS NULL OR length(url_fp) = 64),
    name_in_source      TEXT    NOT NULL CHECK (length(name_in_source) BETWEEN 1 AND 500),
    name_key            TEXT    NOT NULL,
    group_in_source     TEXT    CHECK (group_in_source IS NULL OR length(group_in_source) <= 500),
    number_in_source    INTEGER,
    tvg_shift_minutes   INTEGER CHECK (tvg_shift_minutes IS NULL OR tvg_shift_minutes BETWEEN -720 AND 720),
    -- NULL only for Xtream: the server builds the address from host and stream id (04 10.5)
    url_enc             TEXT    CHECK (url_enc IS NULL OR url_enc GLOB 'v[0-9]*:*'),
    site                TEXT    CHECK (site IS NULL OR length(site) <= 300),
    scheme              TEXT    NOT NULL CHECK (scheme IN ('http', 'https', 'udp', 'rtp', 'rtsp', 'rtmp')),
    list_user_agent_enc TEXT    CHECK (list_user_agent_enc IS NULL OR list_user_agent_enc GLOB 'v[0-9]*:*'),
    list_referer_enc    TEXT    CHECK (list_referer_enc IS NULL OR list_referer_enc GLOB 'v[0-9]*:*'),
    logo_url_enc        TEXT    CHECK (logo_url_enc IS NULL OR logo_url_enc GLOB 'v[0-9]*:*'),
    -- technical state, written only when it changes (04 T-22)
    state               TEXT    NOT NULL DEFAULT 'unknown'
                        CHECK (state IN ('unknown', 'ok', 'failing', 'drm', 'encrypted',
                                         'local_not_allowed', 'unsupported')),
    state_since         INTEGER NOT NULL,
    last_error          TEXT    CHECK (last_error IS NULL OR last_error NOT GLOB '*[^a-z0-9_]*'),
    last_ok_at          INTEGER,
    format              TEXT    CHECK (format IS NULL OR format IN ('ts', 'hls', 'dash')),
    params              TEXT    CHECK (params IS NULL OR json_valid(params)),
    params_at           INTEGER,
    seen_at             INTEGER NOT NULL,
    missing_since       INTEGER,
    created_at          INTEGER NOT NULL,
    updated_at          INTEGER NOT NULL,
    CHECK (url_enc IS NOT NULL OR xtream_stream_id IS NOT NULL)
) STRICT;
CREATE UNIQUE INDEX live_channel_streams_xtream ON live_channel_streams (source_id, xtream_stream_id)
    WHERE xtream_stream_id IS NOT NULL;
CREATE INDEX live_channel_streams_tvg ON live_channel_streams (source_id, tvg_id) WHERE tvg_id IS NOT NULL;
CREATE INDEX live_channel_streams_fp ON live_channel_streams (source_id, url_fp) WHERE url_fp IS NOT NULL;
CREATE INDEX live_channel_streams_name ON live_channel_streams (source_id, name_key);
CREATE INDEX live_channel_streams_channel ON live_channel_streams (channel_id, rank, id);
CREATE INDEX live_channel_streams_tvg_all ON live_channel_streams (tvg_id) WHERE tvg_id IS NOT NULL;

-- channel_id and stream_id point at the entry of the run; a run never holds an address (detail
-- carries codes, numbers and names from the list only).
CREATE TABLE live_source_import_items (
    import_id  INTEGER NOT NULL REFERENCES live_source_imports (id) ON DELETE CASCADE,
    seq        INTEGER NOT NULL CHECK (seq >= 1),
    kind       TEXT    NOT NULL CHECK (kind IN ('new', 'changed', 'missing', 'duplicate', 'faulty')),
    channel_id INTEGER REFERENCES live_channels (id),
    stream_id  INTEGER REFERENCES live_channel_streams (id) ON DELETE SET NULL,
    entry_name TEXT    CHECK (entry_name IS NULL OR length(entry_name) <= 500),
    line       INTEGER,
    detail     TEXT    CHECK (detail IS NULL OR json_valid(detail)),
    excluded   INTEGER NOT NULL DEFAULT 0 CHECK (excluded IN (0, 1)),
    PRIMARY KEY (import_id, seq)
) STRICT, WITHOUT ROWID;
CREATE INDEX live_source_import_items_kind ON live_source_import_items (import_id, kind, seq);
CREATE INDEX live_source_import_items_channel ON live_source_import_items (channel_id) WHERE channel_id IS NOT NULL;
CREATE INDEX live_source_import_items_stream ON live_source_import_items (stream_id) WHERE stream_id IS NOT NULL;

-- What a profile sees: every channel of the offer that is enabled, not missing and not deleted
-- (DR-16, LTV-015.08; no rights per channel). Every viewer query on channels reads this view, never
-- the table. The columns are named, so a later column of live_channels does not change it; it is
-- created anew only when live_channels itself is rebuilt (RD-26).
CREATE VIEW live_visible_channels AS
SELECT id, name, name_norm, sort_key, number, country, language, no_audio, no_video,
       logo_mode, logo_state, logo_hash, bitrate_kbps, created_at, updated_at
FROM live_channels
WHERE enabled = 1 AND missing_since IS NULL AND deleted_at IS NULL;

COMMIT;
PRAGMA foreign_key_check;
PRAGMA foreign_keys=ON;
