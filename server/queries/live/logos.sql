-- Channel logos of live TV, package 6 of concept 31 (package store/liveq, section 10.3, K31-S-05).
-- The server fetches a logo itself in the background; logo_hash versions the recoded file.
-- Keep these comments ASCII: sqlc counts bytes.

-- name: ListLiveLogosDue :many
-- The enabled listed channels whose logo address has not been fetched yet (none), was being fetched
-- when the server stopped (pending) or failed (tried again with the next run), or whose logo is
-- stored in the square form of before package 13 (ok, logo_hash without the mark 'fit-' of
-- logo.Hash: encoded anew in its own proportion), with what keeps the credentials of their source
-- away from the logo address. One portion of the job: the ids after @after, at most @max of them.
SELECT c.id, c.logo_url_enc, c.logo_hash, c.logo_state, s.kind AS source_kind, s.address_enc, s.xtream_user_enc,
       s.xtream_pass_enc, COALESCE(c.http_user_agent, s.user_agent) AS user_agent
FROM live_channels AS c
JOIN live_sources AS s ON s.id = c.source_id
WHERE c.logo_url_enc IS NOT NULL AND c.enabled = 1 AND c.missing_since IS NULL
  AND (c.logo_state IN ('none', 'pending', 'failed')
    OR (c.logo_state = 'ok' AND c.logo_hash NOT LIKE 'fit-%'))
  AND c.id > @after
ORDER BY c.id
LIMIT @max;

-- name: GetLiveLogoAddress :one
-- The logo address of a channel that is still on and listed (no row otherwise): the job looks
-- again right before it fetches a logo.
SELECT logo_url_enc FROM live_channels WHERE id = @id AND enabled = 1 AND missing_since IS NULL;

-- name: SetLiveChannelLogo :exec
UPDATE live_channels SET logo_state = @logo_state, logo_hash = @logo_hash WHERE id = @id;
