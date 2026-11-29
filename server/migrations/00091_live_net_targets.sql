-- Fixed targets in the home network of a live TV source and the receiving interface (concept 28,
-- stage H; 07-datenmodell.md 3.2 and 11.2, 04 T-5 and 10.9, 12 4.5, RT-05).
--
-- live_net_targets: one row is one confirmed target of one source. By default an entry is one
-- address with one port; a small network (at most /28 for IPv4, /124 for IPv6, 16 addresses) or a
-- port range (at most 16 ports) only with the second confirmation wide_confirmed_at. address is the
-- normalised network address; a hostname is resolved when the administrator confirms and stored as
-- addresses, the name stays for display only. proto says what the row allows (S4 of the security
-- review of stage H): a tcp row the connections of HTTP and HTTPS to the address and port, a udp
-- row the reception of UDP or RTP, never both. For UDP a multicast row is the group and its port, a
-- unicast row the allowed sender and the listening port (stage H interpretation A-3); the listening
-- address comes from live_sources.listen_interface when the socket is bound. A udp row listens on a
-- port from 1024; a multicast group is always a udp row (checked by the service).
--
-- Stage H builds the table without the second owner epg_source_id (interpretation A-1/A-2): the EPG
-- sources come with stage 2, which rebuilds this small table with that column and the table CHECK
-- "exactly one owner" (a table CHECK cannot be added with ALTER, 07 11.2).
--
-- What the schema cannot check the service checks when saving and netguard on every connection: at
-- most 16 rows per source, never a network that holds a gateway, never an address that can never be
-- confirmed (loopback, link local, the own addresses and networks). Every change or removal raises
-- live_sources.rules_rev in the same transaction.
--
-- live_sources.listen_interface: the name of the network interface a UDP or RTP source receives on
-- (stage H interpretation A-4). NULL: no interface chosen, no UDP reception.

-- +goose Up
-- +goose NO TRANSACTION
PRAGMA foreign_keys=OFF;
BEGIN;

CREATE TABLE live_net_targets (
    id                INTEGER PRIMARY KEY,
    source_id         INTEGER NOT NULL REFERENCES live_sources (id) ON DELETE CASCADE,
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
    CHECK ((family = 4) = (instr(address, ':') = 0)),
    CHECK (proto = 'tcp' OR port_from >= 1024),
    CHECK ((family = 4 AND prefix_len BETWEEN 28 AND 32) OR (family = 6 AND prefix_len BETWEEN 124 AND 128)),
    CHECK (((family = 4 AND prefix_len < 32) OR (family = 6 AND prefix_len < 128) OR port_to > port_from)
           = (wide_confirmed_at IS NOT NULL))
) STRICT;
CREATE INDEX live_net_targets_source ON live_net_targets (source_id);
CREATE INDEX live_net_targets_confirmed_by ON live_net_targets (confirmed_by) WHERE confirmed_by IS NOT NULL;

ALTER TABLE live_sources ADD COLUMN listen_interface TEXT
    CHECK (listen_interface IS NULL OR length(listen_interface) BETWEEN 1 AND 64);

COMMIT;
PRAGMA foreign_key_check;
PRAGMA foreign_keys=ON;
