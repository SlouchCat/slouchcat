-- Live TV, package 2 of concept 31 (section 8.4): the network grants of the sources. Only the
-- reception of live TV reads them (package live); netguard keeps refusing local targets for
-- everything else. Times are Unix milliseconds.

-- name: ListLiveGrants :many
-- Every decided grant with the e-mail of the administrator who decided (NULL when the account is
-- gone): read at every reload of the catalog and by listLiveGrants.
SELECT g.id, g.source_id, g.kind, g.state, g.ip, g.port, g.scheme, g.path, g.exact, g.source_ip, g.interface,
       g.account_id, g.decided_at, a.email AS decided_by
FROM live_grants AS g
LEFT JOIN accounts AS a ON a.id = g.account_id
ORDER BY g.source_id, g.kind, g.id;

-- name: UpsertLiveGrant :exec
-- A decision of one target: a new target is stored, a decided one takes the new state, person and
-- time (a refused target granted later, or the other way round); the grant of a folder widens one of the
-- address that ends in "/" (exact).
INSERT INTO live_grants (source_id, kind, state, ip, port, scheme, path, exact, source_ip, interface, account_id, decided_at)
VALUES (@source_id, @kind, @state, @ip, @port, @scheme, @path, @exact, @source_ip, @interface, @account_id, @now)
ON CONFLICT (source_id, kind, ip, port, scheme, path, source_ip, interface)
DO UPDATE SET state = excluded.state, exact = excluded.exact, account_id = excluded.account_id, decided_at = excluded.decided_at;

-- name: DeleteLiveGrant :one
-- Revoking deletes the row, so a refused target is proposed again.
DELETE FROM live_grants WHERE id = @id
RETURNING source_id;
