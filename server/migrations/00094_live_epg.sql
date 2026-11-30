-- Live TV stage 2 "Programmzeitschrift" (concept 28, 07-datenmodell.md 3.1, 3.2, 3.5, 3.6, 3.10 and
-- 11.2; 09 2, 5 and 10): the programme guide sources, their import runs, the mapping of a channel
-- to one guide channel, the reminders of the profiles and the guide settings. The programmes
-- themselves live in epg.db, which the server builds and rebuilds itself (no migration, ADR 0049).
-- Times are Unix milliseconds.
--
--   live_epg_sources   one row per guide source: file (an upload), url (an XMLTV address, encrypted
--                      in url_enc like the live sources, v0: in a backup without secrets, RD-08) or
--                      xtream (xmltv.php of an input source, input_source_id). position orders the
--                      automatic mapping only. AUTOINCREMENT: an id is never used twice, because
--                      epg.db keeps the source id of its rows.
--   live_epg_imports   the report of one run of a source; the service keeps the last 10 per source.
--   live_channel_epg   the one mapping of a channel (DR-19): auto, manual or none ("on purpose
--                      without guide"); no row means no mapping. Deleting a guide source takes its
--                      mappings along; a channel is never deleted while a row points at it (the
--                      tombstone of a channel deletes its mapping itself). WITHOUT ROWID, so the key
--                      channel_id is an index of its own (RD-04).
--   live_reminders     a reminder of a profile for one programme (DR-08, 09 10): the programme
--                      reference (column group P, 07 3.10) has no foreign key, so a reminder
--                      outlives its guide source. Only one open reminder per profile, channel,
--                      start and normalised title (RD-20). The moment itself is the job
--                      livetv.reminder.fire.
--   live_config        epg_days (preview 1 to 14 days), epg_lookback_hours (6 to 72 hours) and
--                      epg_images (programme images on or off) of 09 2.6, 2.7 and 9.
--   live_net_targets   rebuilt with the second owner epg_source_id (E-28-25 (a), stage H
--                      interpretations A-1/A-2): a target belongs to exactly one live source or
--                      one guide source, and a target of a guide source is tcp only (stage 2
--                      interpretation Z-5: XMLTV comes over HTTP). Every row of stage H is copied
--                      with its live source. The rebuild comes after live_epg_sources, which the
--                      new column points at; a table CHECK cannot be added with ALTER (07 11.2).

-- +goose Up
-- +goose NO TRANSACTION
PRAGMA foreign_keys=OFF;
BEGIN;

CREATE TABLE live_epg_sources (
    id               INTEGER PRIMARY KEY AUTOINCREMENT,
    kind             TEXT    NOT NULL CHECK (kind IN ('file', 'url', 'xtream')),
    name             TEXT    NOT NULL CHECK (length(name) BETWEEN 1 AND 200),
    -- for the automatic mapping only
    position         INTEGER NOT NULL CHECK (position >= 0),
    enabled          INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1)),
    url_enc          TEXT    CHECK (url_enc IS NULL OR url_enc GLOB 'v[0-9]*:*'),
    site             TEXT    CHECK (site IS NULL OR length(site) <= 300),
    input_source_id  INTEGER REFERENCES live_sources (id) ON DELETE CASCADE,
    file_sha256      TEXT    CHECK (file_sha256 IS NULL OR length(file_sha256) = 64),
    naive_tz         TEXT    NOT NULL DEFAULT 'UTC',
    shift_minutes    INTEGER NOT NULL DEFAULT 0 CHECK (shift_minutes BETWEEN -720 AND 720),
    preferred_lang   TEXT    CHECK (preferred_lang IS NULL OR length(preferred_lang) BETWEEN 2 AND 3),
    -- the service writes 1440 for a new url or xtream source (09 2.5); a file is never fetched
    every_minutes    INTEGER CHECK (every_minutes IS NULL OR every_minutes BETWEEN 60 AND 10080),
    next_fetch_at    INTEGER,
    etag             TEXT,
    last_modified    TEXT,
    content_sha256   TEXT    CHECK (content_sha256 IS NULL OR length(content_sha256) = 64),
    -- "Programmdaten vom ..."
    last_success_at  INTEGER,
    last_attempt_at  INTEGER,
    state            TEXT    NOT NULL DEFAULT 'new'
                     CHECK (state IN ('new', 'ok', 'unchanged', 'failed', 'held', 'running')),
    state_reason     TEXT    CHECK (state_reason IS NULL OR state_reason NOT GLOB '*[^a-z0-9_]*'),
    created_at       INTEGER NOT NULL,
    updated_at       INTEGER NOT NULL,
    CHECK ((kind = 'url') = (url_enc IS NOT NULL)),
    CHECK ((kind = 'xtream') = (input_source_id IS NOT NULL)),
    CHECK ((kind = 'file') = (file_sha256 IS NOT NULL)),
    CHECK (kind <> 'file' OR every_minutes IS NULL)
) STRICT;
-- livetv.epg.poll
CREATE INDEX live_epg_sources_due ON live_epg_sources (next_fetch_at)
    WHERE enabled = 1 AND every_minutes IS NOT NULL;
CREATE INDEX live_epg_sources_input ON live_epg_sources (input_source_id) WHERE input_source_id IS NOT NULL;

CREATE TABLE live_epg_imports (
    id               INTEGER PRIMARY KEY,
    source_id        INTEGER NOT NULL REFERENCES live_epg_sources (id) ON DELETE CASCADE,
    started_at       INTEGER NOT NULL,
    finished_at      INTEGER,
    outcome          TEXT    NOT NULL CHECK (outcome IN ('running', 'ok', 'unchanged', 'failed', 'held')),
    bytes_packed     INTEGER,
    bytes_unpacked   INTEGER,
    channels_seen    INTEGER,
    programmes_kept  INTEGER,
    counters         TEXT    NOT NULL DEFAULT '{}' CHECK (json_valid(counters)),
    error            TEXT    CHECK (error IS NULL OR error NOT GLOB '*[^a-z0-9_]*'),
    -- the byte position of the error (09 3.6)
    error_offset     INTEGER
) STRICT;
CREATE INDEX live_epg_imports_source ON live_epg_imports (source_id, started_at DESC);

CREATE TABLE live_channel_epg (
    channel_id      INTEGER NOT NULL PRIMARY KEY REFERENCES live_channels (id),
    mode            TEXT    NOT NULL CHECK (mode IN ('auto', 'manual', 'none')),
    reason          TEXT    CHECK (reason IS NULL OR reason IN ('xtream_id', 'tvg_id', 'suggestion', 'admin')),
    source_id       INTEGER REFERENCES live_epg_sources (id) ON DELETE CASCADE,
    xmltv_id        TEXT    CHECK (xmltv_id IS NULL OR length(xmltv_id) BETWEEN 1 AND 500),
    shift_minutes   INTEGER NOT NULL DEFAULT 0 CHECK (shift_minutes BETWEEN -720 AND 720),
    shift_origin    TEXT    NOT NULL DEFAULT 'none' CHECK (shift_origin IN ('none', 'list', 'admin')),
    -- xmltv_id was missing in the last import
    orphaned_since  INTEGER,
    updated_at      INTEGER NOT NULL,
    CHECK ((mode = 'none') = (source_id IS NULL AND xmltv_id IS NULL)),
    CHECK ((source_id IS NULL) = (xmltv_id IS NULL))
) STRICT, WITHOUT ROWID;
-- the import: which channels hang on a guide channel
CREATE INDEX live_channel_epg_target ON live_channel_epg (source_id, xmltv_id);

CREATE TABLE live_reminders (
    id                     TEXT    PRIMARY KEY CHECK (length(id) = 26),
    profile_id             INTEGER NOT NULL REFERENCES profiles (id) ON DELETE CASCADE,
    account_id             INTEGER NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
    lead_minutes           INTEGER NOT NULL DEFAULT 5 CHECK (lead_minutes IN (0, 5, 15, 30)),
    remind_at              INTEGER NOT NULL,
    state                  TEXT    NOT NULL DEFAULT 'planned'
                           CHECK (state IN ('planned', 'sent', 'missed', 'cancelled', 'dropped')),
    channel_id             INTEGER NOT NULL REFERENCES live_channels (id),
    -- programme reference (column group P, 07 3.10)
    epg_source_id          INTEGER,
    epg_xmltv_id           TEXT,
    prog_start_utc         INTEGER NOT NULL,
    prog_stop_utc          INTEGER,
    prog_title             TEXT    NOT NULL CHECK (length(prog_title) BETWEEN 1 AND 500),
    prog_title_norm        TEXT    NOT NULL,
    prog_subtitle          TEXT,
    prog_episode_ns        TEXT,
    prog_episode_onscreen  TEXT,
    prog_ext_id            TEXT,
    prog_match_state       TEXT    NOT NULL DEFAULT 'exact'
                           CHECK (prog_match_state IN ('exact', 'moved_auto', 'ambiguous', 'missing')),
    created_at             INTEGER NOT NULL,
    updated_at             INTEGER NOT NULL
) STRICT;
-- RD-20: only the open ones are unique
CREATE UNIQUE INDEX live_reminders_once ON live_reminders (profile_id, channel_id, prog_start_utc, prog_title_norm)
    WHERE state = 'planned';
-- LS-13
CREATE INDEX live_reminders_profile ON live_reminders (profile_id, prog_start_utc);
-- reconcile, foreign key
CREATE INDEX live_reminders_channel ON live_reminders (channel_id, prog_start_utc);
CREATE INDEX live_reminders_account ON live_reminders (account_id);

ALTER TABLE live_config ADD COLUMN epg_days INTEGER NOT NULL DEFAULT 7 CHECK (epg_days BETWEEN 1 AND 14);
ALTER TABLE live_config ADD COLUMN epg_lookback_hours INTEGER NOT NULL DEFAULT 24
    CHECK (epg_lookback_hours BETWEEN 6 AND 72);
ALTER TABLE live_config ADD COLUMN epg_images INTEGER NOT NULL DEFAULT 1 CHECK (epg_images IN (0, 1));

CREATE TABLE live_net_targets_new (
    id                INTEGER PRIMARY KEY,
    -- exactly one owner: a live source or a guide source (E-28-25 (a))
    source_id         INTEGER REFERENCES live_sources (id) ON DELETE CASCADE,
    epg_source_id     INTEGER REFERENCES live_epg_sources (id) ON DELETE CASCADE,
    -- tcp: HTTP and HTTPS connections; udp: UDP and RTP reception (port = listening port)
    proto             TEXT    NOT NULL CHECK (proto IN ('tcp', 'udp')),
    family            INTEGER NOT NULL CHECK (family IN (4, 6)),
    -- normalised network address; the form follows the family (IPv6 from two characters, "fd::")
    address           TEXT    NOT NULL CHECK (length(address) BETWEEN 2 AND 39),
    prefix_len        INTEGER NOT NULL,
    port_from         INTEGER NOT NULL CHECK (port_from BETWEEN 1 AND 65535),
    port_to           INTEGER NOT NULL CHECK (port_to BETWEEN port_from AND 65535 AND port_to - port_from < 16),
    -- display only: the name the addresses were resolved from
    hostname          TEXT    CHECK (hostname IS NULL OR length(hostname) BETWEEN 1 AND 253),
    confirmed_by      INTEGER REFERENCES accounts (id) ON DELETE SET NULL,
    confirmed_at      INTEGER NOT NULL,
    -- the second confirmation for a network or a port range (RT-05)
    wide_confirmed_at INTEGER,
    CHECK ((source_id IS NULL) <> (epg_source_id IS NULL)),
    CHECK (epg_source_id IS NULL OR proto = 'tcp'),
    CHECK ((family = 4) = (instr(address, ':') = 0)),
    CHECK (proto = 'tcp' OR port_from >= 1024),
    CHECK ((family = 4 AND prefix_len BETWEEN 28 AND 32) OR (family = 6 AND prefix_len BETWEEN 124 AND 128)),
    CHECK (((family = 4 AND prefix_len < 32) OR (family = 6 AND prefix_len < 128) OR port_to > port_from)
           = (wide_confirmed_at IS NOT NULL))
) STRICT;

INSERT INTO live_net_targets_new (id, source_id, epg_source_id, proto, family, address, prefix_len, port_from,
                                  port_to, hostname, confirmed_by, confirmed_at, wide_confirmed_at)
SELECT id, source_id, NULL, proto, family, address, prefix_len, port_from,
       port_to, hostname, confirmed_by, confirmed_at, wide_confirmed_at
FROM live_net_targets;

DROP TABLE live_net_targets;
ALTER TABLE live_net_targets_new RENAME TO live_net_targets;

CREATE INDEX live_net_targets_source ON live_net_targets (source_id) WHERE source_id IS NOT NULL;
CREATE INDEX live_net_targets_epg ON live_net_targets (epg_source_id) WHERE epg_source_id IS NOT NULL;
CREATE INDEX live_net_targets_confirmed_by ON live_net_targets (confirmed_by) WHERE confirmed_by IS NOT NULL;

COMMIT;
PRAGMA foreign_key_check;
PRAGMA foreign_keys=ON;
