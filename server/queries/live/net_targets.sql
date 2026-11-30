-- Fixed targets in the home network of a live TV source and its receiving interface (package
-- store/liveq, concept 28 stage H, 07-datenmodell.md 3.2; owner: package live/catalog). proto is
-- tcp (HTTP, HTTPS) or udp (UDP, RTP reception); a row allows only its protocol. No column
-- holds a secret: address, ports and hostname are part of the backup. The service checks the rules
-- the schema cannot (at most 16 rows per source, no gateway, nothing that can never be confirmed)
-- and raises live_sources.rules_rev with BumpLiveSourceRules in the same transaction as every
-- change here. Times are Unix milliseconds. Since stage 2 a row belongs to a live source
-- (source_id) or to an EPG source (epg_source_id, tcp only, E-28-25 (a)); an EPG source has no
-- rule revision in the table, the catalogue ends its running fetch in memory.

-- name: ListLiveNetTargets :many
SELECT * FROM live_net_targets WHERE source_id = ? ORDER BY proto, family, address, prefix_len, port_from, id;

-- name: ListAllLiveNetTargets :many
-- The targets of every live source, for the guards per source and rule version.
SELECT * FROM live_net_targets WHERE source_id IS NOT NULL
ORDER BY source_id, proto, family, address, prefix_len, port_from, id;

-- name: ListLiveEPGNetTargets :many
-- The targets of one EPG source (stage 2).
SELECT * FROM live_net_targets WHERE epg_source_id = ? ORDER BY proto, family, address, prefix_len, port_from, id;

-- name: GetLiveNetTarget :one
SELECT * FROM live_net_targets WHERE id = @id AND source_id = @source_id;

-- name: CountLiveNetTargets :one
SELECT count(*) FROM live_net_targets WHERE source_id = ?;

-- name: CountAllLiveNetTargets :one
-- The number of confirmed targets of the overview (LA-01).
SELECT count(*) FROM live_net_targets;

-- name: InsertLiveNetTarget :one
-- Exactly one of source_id and epg_source_id (the CHECK of the table).
INSERT INTO live_net_targets (source_id, epg_source_id, proto, family, address, prefix_len, port_from, port_to,
                              hostname, confirmed_by, confirmed_at, wide_confirmed_at)
VALUES (sqlc.narg('source_id'), sqlc.narg('epg_source_id'), @proto, @family, @address, @prefix_len, @port_from, @port_to, sqlc.narg('hostname'),
        sqlc.narg('confirmed_by'), @confirmed_at, sqlc.narg('wide_confirmed_at'))
RETURNING id;

-- name: DeleteLiveNetTarget :execrows
-- Revoking one target (LA-03 step 2a).
DELETE FROM live_net_targets WHERE id = @id AND source_id = @source_id;

-- name: DeleteLiveEPGNetTarget :execrows
-- Revoking one target of an EPG source (stage 2, LA-10).
DELETE FROM live_net_targets WHERE id = @id AND epg_source_id = @epg_source_id;

-- name: DeleteLiveNetTargets :execrows
-- Replacing the whole list of a source: the service deletes and inserts again in one transaction.
DELETE FROM live_net_targets WHERE source_id = ?;

-- name: SetLiveSourceListenInterface :exec
-- The interface a UDP or RTP source receives on; NULL = none chosen.
UPDATE live_sources SET listen_interface = sqlc.narg('listen_interface'), updated_at = @now WHERE id = @id;
