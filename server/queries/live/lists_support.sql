-- Around the channel lists of concept 34, sections 4.1 and 4.3 to 4.5 (package store/liveq,
-- internal/live/lists_support.go): logos before the choice, mapping before saving, the interface of
-- the grants, the switch of the quality. Keep these comments ASCII: sqlc counts bytes.

-- name: GetLiveEntryLogoSource :one
-- What fetching the logo of an entry needs: its address, and what keeps the credentials of the source
-- away from it (as ListLiveLogosDue).
SELECT e.id, e.logo_url_enc, s.kind AS source_kind, s.address_enc, s.xtream_user_enc, s.xtream_pass_enc,
       COALESCE(e.http_user_agent, s.user_agent) AS user_agent
FROM live_source_entries AS e
JOIN live_sources AS s ON s.id = e.source_id
WHERE e.id = @id;
