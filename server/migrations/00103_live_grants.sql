-- Live TV («Fernsehen»), package 2 of concept 31 (sections 5.9 and 8.4): the network grants of a
-- source. Only the reception of live TV asks this table; netguard keeps refusing local targets for
-- everything else.
--
--   * A grant belongs to one source and goes with it. kind multicast: a group (ip) with port,
--     scheme udp or rtp, the source of a source-specific group (source_ip, '' for any source) and
--     the interface. kind local: an address in the home network with scheme http or https, port and
--     path exactly (for HLS the playlist and the folder of its segments, a path ending in '/').
--   * ip is the normalised form (IPv4 in IPv6 unmapped), so two spellings are one target. Names are
--     resolved when the administrator decides; the addresses shown are stored.
--   * state refused keeps a refused proposal from coming back; revoking deletes the row.
--   * account_id is the administrator who decided (NULL when the account is gone).
--   * The optional parts are '' instead of NULL, so the UNIQUE over the target holds.

-- +goose Up
-- +goose NO TRANSACTION
PRAGMA foreign_keys=OFF;
BEGIN;

CREATE TABLE live_grants (
    id         INTEGER PRIMARY KEY,
    source_id  INTEGER NOT NULL REFERENCES live_sources (id) ON DELETE CASCADE,
    kind       TEXT    NOT NULL CHECK (kind IN ('multicast', 'local')),
    state      TEXT    NOT NULL CHECK (state IN ('granted', 'refused')),
    ip         TEXT    NOT NULL CHECK (length(ip) BETWEEN 2 AND 45),
    port       INTEGER NOT NULL CHECK (port BETWEEN 1 AND 65535),
    scheme     TEXT    NOT NULL,
    path       TEXT    NOT NULL DEFAULT '' CHECK (length(path) <= 2048),
    source_ip  TEXT    NOT NULL DEFAULT '' CHECK (length(source_ip) <= 45),
    interface  TEXT    NOT NULL DEFAULT '' CHECK (length(interface) <= 64),
    account_id INTEGER REFERENCES accounts (id) ON DELETE SET NULL,
    decided_at INTEGER NOT NULL,
    CHECK (CASE kind
               WHEN 'multicast' THEN scheme IN ('udp', 'rtp') AND path = ''
               ELSE scheme IN ('http', 'https') AND path LIKE '/%' AND source_ip = '' AND interface = ''
           END),
    UNIQUE (source_id, kind, ip, port, scheme, path, source_ip, interface)
) STRICT;

CREATE INDEX live_grants_target ON live_grants (kind, ip, port);

COMMIT;
PRAGMA foreign_key_check;
PRAGMA foreign_keys=ON;
