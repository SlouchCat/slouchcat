-- Schema of epg.db, the programme data of live TV (concept 28, 07-datenmodell.md 3.7, E-28-24 (a),
-- ADR 0049). epg.db is a file of its own next to slouchcat.db: it is rebuilt, never migrated (the
-- named exception to rule 5), and it is in no backup and no VACUUM INTO. Every change of this file
-- raises epgschema.Version; store.OpenEPG writes that number into PRAGMA user_version, and a file
-- with another number is rebuilt by package live/epg. The store package applies this file in one
-- transaction to an empty database file.
--
-- Times are Unix milliseconds (UTC). source_id and channel_id name rows of slouchcat.db
-- (live_epg_sources, live_channels): another file, so no foreign key; package live/epg keeps them
-- in step. No table here is a title table (rule 2).

CREATE TABLE epg_channels (
    id             INTEGER PRIMARY KEY,
    source_id      INTEGER NOT NULL,                -- live_epg_sources.id in slouchcat.db
    xmltv_id       TEXT    NOT NULL,
    display_names  TEXT    NOT NULL CHECK (json_valid(display_names)),
    name_norm      TEXT    NOT NULL,
    icon_url       TEXT,                            -- only a proposal for the channel admin (09 9)
    last_seen_at   INTEGER NOT NULL,
    UNIQUE (source_id, xmltv_id)
) STRICT;
CREATE INDEX epg_channels_norm ON epg_channels (name_norm);

-- Titles and episode titles, each text once per kind; programmes point at them.
CREATE TABLE epg_titles (
    id         INTEGER PRIMARY KEY,
    kind       TEXT NOT NULL CHECK (kind IN ('title', 'subtitle')),
    text       TEXT NOT NULL,
    text_norm  TEXT NOT NULL,
    UNIQUE (kind, text)
) STRICT;
CREATE INDEX epg_titles_norm ON epg_titles (kind, text_norm);

-- Programme search over titles and episode titles (Z-4): an external-content FTS5 table over
-- epg_titles, addressed by rowid, kept by the triggers below as in 00015_discover.sql. Prefix
-- queries from the second character; diacritics folded.
CREATE VIRTUAL TABLE epg_titles_fts USING fts5(
    text,
    content = 'epg_titles',
    content_rowid = 'id',
    tokenize = 'unicode61 remove_diacritics 2',
    prefix = '2 3'
);

CREATE TRIGGER epg_titles_insert AFTER INSERT ON epg_titles
BEGIN
    INSERT INTO epg_titles_fts (rowid, text) VALUES (NEW.id, NEW.text);
END;

CREATE TRIGGER epg_titles_delete AFTER DELETE ON epg_titles
BEGIN
    INSERT INTO epg_titles_fts (epg_titles_fts, rowid, text) VALUES ('delete', OLD.id, OLD.text);
END;

CREATE TRIGGER epg_titles_update AFTER UPDATE OF text ON epg_titles
WHEN NEW.text IS NOT OLD.text
BEGIN
    INSERT INTO epg_titles_fts (epg_titles_fts, rowid, text) VALUES ('delete', OLD.id, OLD.text);
    INSERT INTO epg_titles_fts (rowid, text) VALUES (NEW.id, NEW.text);
END;

CREATE TABLE epg_programmes (
    id                INTEGER PRIMARY KEY,           -- changes with every import, never referenced
    epg_channel_id    INTEGER NOT NULL REFERENCES epg_channels (id) ON DELETE CASCADE,
    start_utc         INTEGER NOT NULL,
    stop_utc          INTEGER,                       -- NULL: end unknown
    flags             INTEGER NOT NULL DEFAULT 0,    -- end_derived, end_unknown, time_derived,
                                                     -- time_ambiguous, shifted, overlap (09 4)
    title_id          INTEGER NOT NULL REFERENCES epg_titles (id),
    subtitle_id       INTEGER REFERENCES epg_titles (id),
    title_norm        TEXT    NOT NULL,
    description       TEXT,
    categories        TEXT,                          -- up to 10, separated by U+001F
    episode_ns        TEXT,
    episode_onscreen  TEXT,
    ext_prog_id       TEXT,                          -- dd_progid
    is_new            INTEGER NOT NULL DEFAULT 0 CHECK (is_new IN (0, 1)),
    is_rerun          INTEGER NOT NULL DEFAULT 0 CHECK (is_rerun IN (0, 1)), -- previously-shown
    year              INTEGER,
    icon_url          TEXT,
    CHECK (stop_utc IS NULL OR stop_utc > start_utc)
) STRICT;
-- No uniqueness on (epg_channel_id, start_utc): overlaps with the same start are allowed (09 4).
CREATE INDEX epg_programmes_channel_start ON epg_programmes (epg_channel_id, start_utc);
CREATE INDEX epg_programmes_title_start ON epg_programmes (title_id, start_utc);
CREATE INDEX epg_programmes_stop ON epg_programmes (stop_utc);
CREATE INDEX epg_programmes_subtitle ON epg_programmes (subtitle_id) WHERE subtitle_id IS NOT NULL;
-- getLiveProgrammeImage serves an image only while a programme on a visible channel names it.
CREATE INDEX epg_programmes_icon ON epg_programmes (icon_url) WHERE icon_url IS NOT NULL;

-- The parsed programmes of one import, emptied at the start of every import of a source; the
-- import swaps them in per channel and time window (09 3).
CREATE TABLE epg_stage (
    source_id         INTEGER NOT NULL,
    epg_channel_id    INTEGER NOT NULL,
    start_utc         INTEGER NOT NULL,
    stop_utc          INTEGER,
    flags             INTEGER NOT NULL,
    title             TEXT    NOT NULL,
    subtitle          TEXT,
    title_norm        TEXT    NOT NULL,
    description       TEXT,
    categories        TEXT,
    episode_ns        TEXT,
    episode_onscreen  TEXT,
    ext_prog_id       TEXT,
    is_new            INTEGER NOT NULL,
    is_rerun          INTEGER NOT NULL,
    year              INTEGER,
    icon_url          TEXT
) STRICT;
CREATE INDEX epg_stage_channel ON epg_stage (source_id, epg_channel_id, start_utc);

-- Programme images fetched through the server (09 9): state per address hash, with the address
-- itself so that an image is served only for the programmes that name it.
CREATE TABLE epg_images (
    url_sha256   TEXT PRIMARY KEY CHECK (length(url_sha256) = 64),
    url          TEXT NOT NULL,
    state        TEXT NOT NULL CHECK (state IN ('ok', 'failed')),
    bytes        INTEGER,
    fetched_at   INTEGER NOT NULL,
    retry_after  INTEGER
) STRICT;

-- Proposals of the mapping (09 5.1 steps 3 to 5, LA-11 "unsure"), rebuilt after every import.
CREATE TABLE epg_suggestions (
    channel_id      INTEGER NOT NULL,                -- live_channels.id in slouchcat.db
    epg_channel_id  INTEGER NOT NULL REFERENCES epg_channels (id) ON DELETE CASCADE,
    rank            INTEGER NOT NULL CHECK (rank BETWEEN 50 AND 90),
    reason          TEXT    NOT NULL CHECK (reason IN ('name_unique', 'name_multi', 'name_similar')),
    PRIMARY KEY (channel_id, epg_channel_id)
) STRICT, WITHOUT ROWID;
CREATE INDEX epg_suggestions_rank ON epg_suggestions (rank DESC, channel_id);
CREATE INDEX epg_suggestions_epg ON epg_suggestions (epg_channel_id);
