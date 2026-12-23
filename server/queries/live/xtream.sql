-- Xtream logins as live TV sources, package 5 of concept 31 (package store/liveq, section 10). The
-- server address, the user and the password are stored encrypted; the queries never decrypt. Times
-- are Unix milliseconds. Keep these comments ASCII: sqlc counts bytes.

-- name: InsertLiveXtreamSource :one
-- An Xtream login with its settings and the state of its first login (createLiveSource).
INSERT INTO live_sources (id, kind, name, address_enc, origin, xtream_user_enc, xtream_pass_enc, slots, shares_slots_with,
                          lock_ms, only_home, user_agent, guide_timezone, xtream_status,
                          xtream_expires_at, xtream_max_conn, xtream_active_cons, xtream_http_only, created_at, updated_at)
VALUES ((SELECT last + 1 FROM live_source_ids), 'xtream', @name, @address_enc, @origin, @xtream_user_enc, @xtream_pass_enc, @slots, @shares_slots_with,
        @lock_ms, @only_home, @user_agent, @guide_timezone, @xtream_status,
        @xtream_expires_at, @xtream_max_conn, @xtream_active_cons, @xtream_http_only, @now, @now)
RETURNING id;

-- name: SetLiveXtreamLogin :execrows
-- New login fields of an Xtream source (updateLiveSource), only after they logged in.
UPDATE live_sources
SET address_enc = @address_enc, origin = @origin, xtream_user_enc = @xtream_user_enc, xtream_pass_enc = @xtream_pass_enc,
    xtream_http_only = @xtream_http_only, updated_at = @now
WHERE id = @id AND kind = 'xtream';

-- name: SetLiveXtreamState :exec
-- The state of a login from player_api.php; a refused login keeps the last known end and counts.
UPDATE live_sources
SET xtream_status = @xtream_status, xtream_expires_at = @xtream_expires_at, xtream_max_conn = @xtream_max_conn,
    xtream_active_cons = @xtream_active_cons
WHERE id = @id AND kind = 'xtream';

-- name: SetLiveXtreamStatus :exec
-- Only the status of a login (a refused login, an expired account).
UPDATE live_sources SET xtream_status = @xtream_status WHERE id = @id AND kind = 'xtream';
