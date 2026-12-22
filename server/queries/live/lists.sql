-- Live TV lists and their sync, package 3 of concept 31 (package store/liveq, sections 9.1 to 9.3
-- and 11.6). Addresses, logo addresses and stream addresses are stored encrypted; the queries never
-- decrypt. Times are Unix milliseconds. Keep these comments ASCII: sqlc counts bytes.

-- name: InsertLiveSourceFull :one
-- A source of any kind built so far with its settings (createLiveSource, createLiveSourceFile).
INSERT INTO live_sources (id, kind, name, address_enc, origin, slots, shares_slots_with, lock_ms, only_home,
                          user_agent, guide_timezone, created_at, updated_at)
VALUES ((SELECT last + 1 FROM live_source_ids), @kind, @name, @address_enc, @origin, @slots, @shares_slots_with, @lock_ms, @only_home,
        @user_agent, @guide_timezone, @now, @now)
RETURNING *;

-- name: UpdateLiveSourceFields :execrows
-- The caller reads the source first and writes every field (an absent field keeps its old value).
UPDATE live_sources
SET name = @name, address_enc = @address_enc, origin = @origin, slots = @slots, shares_slots_with = @shares_slots_with,
    lock_ms = @lock_ms, only_home = @only_home, user_agent = @user_agent,
    guide_timezone = @guide_timezone, updated_at = @now
WHERE id = @id;

-- name: ListLiveSourcesAdmin :many
-- Every source (id 0) or one, with the count of its channels and the one channel of a single address,
-- ordered by name, then id (listLiveSources). Of the secrets the user of an Xtream login is read (the
-- administration shows it, section 10.3) and the server of a login, shown without user info and
-- query (only for the kind xtream, in Go); never another address or a password. Package 14.4: the
-- channel list against the offer (LiveSourceOffer: entries, those in the offer, chosen groups, groups
-- not chosen with channels in the offer and those channels, new groups, new entries), the version of
-- the list and the report of the last sync. Concept 34: whether it still has a draft.
SELECT s.id, s.kind, s.name, s.origin, s.slots, s.shares_slots_with, s.lock_ms, s.only_home,
       CAST((SELECT count(*) FROM live_source_entries AS e WHERE e.source_id = s.id) AS INTEGER) AS offer_total,
       CAST((SELECT count(*) FROM live_channels AS c WHERE c.source_id = s.id AND c.entry_id IS NOT NULL) AS INTEGER) AS offer_offered,
       CAST((SELECT count(*) FROM live_source_groups AS g WHERE g.source_id = s.id AND g.chosen = 1) AS INTEGER) AS offer_chosen_groups,
       CAST((SELECT count(*) FROM live_source_groups AS g WHERE g.source_id = s.id AND g.chosen = 0
             AND EXISTS (SELECT 1 FROM live_source_entries AS e JOIN live_channels AS c ON c.entry_id = e.id
                         WHERE e.source_group_id = g.id)) AS INTEGER) AS offer_marked_groups,
       CAST((SELECT count(*) FROM live_channels AS c JOIN live_source_entries AS e ON e.id = c.entry_id
             JOIN live_source_groups AS g ON g.id = e.source_group_id
             WHERE c.source_id = s.id AND g.chosen = 0) AS INTEGER) AS offer_singles,
       CAST((SELECT count(*) FROM live_source_groups AS g WHERE g.source_id = s.id AND g.is_new = 1) AS INTEGER) AS offer_new_groups,
       CAST((SELECT count(*) FROM live_source_entries AS e WHERE e.source_id = s.id AND e.is_new = 1) AS INTEGER) AS offer_new_entries,
       s.list_version, s.sync_report, CAST(s.setup IS NOT NULL AS INTEGER) AS has_setup,
       s.user_agent, s.guide_timezone, s.sync_at, s.sync_result, s.created_at, s.address_enc IS NULL AS from_file,
       s.xtream_user_enc, s.xtream_status, s.xtream_expires_at, s.xtream_max_conn, s.xtream_active_cons, s.xtream_http_only,
       s.address_enc AS xtream_server_enc,
       CAST((SELECT count(*) FROM live_channels AS c WHERE c.source_id = s.id) AS INTEGER) AS channel_count,
       CAST(COALESCE((SELECT c.id FROM live_channels AS c WHERE c.source_id = s.id AND c.source_key = 'stream'), 0) AS INTEGER) AS channel_id
FROM live_sources AS s
WHERE s.id = @id OR @id = 0
ORDER BY s.name, s.id;

-- name: LiveSourceExists :one
SELECT count(*) FROM live_sources WHERE id = @id;

-- name: ListLiveChannelNumbers :many
-- Every number in use, for the numbers of new channels (unique across all sources, 9.3).
SELECT number FROM live_channels WHERE number IS NOT NULL ORDER BY number;

-- name: InsertLiveListChannel :one
-- The id goes back for the group of the new channel (plan k31-paket-10, D4); entry_id is its entry
-- in the channel list of the source (package 14.1).
INSERT INTO live_channels (source_id, entry_id, source_key, name, number, group_title, tvg_id, tvg_name, logo_url_enc,
                           http_user_agent, http_referrer, stream_url_enc, enabled, unplayable, created_at)
VALUES (@source_id, @entry_id, @source_key, @name, @number, @group_title, @tvg_id, @tvg_name, @logo_url_enc,
        @http_user_agent, @http_referrer, @stream_url_enc, @enabled, @unplayable, @now)
RETURNING id;

-- name: UpdateLiveListChannel :exec
-- A sync changes only what the source says; the own name, the number, the groups, on and off and
-- keeping warm stay (9.3). group_title is the group in the source only (plan k31-paket-10, D3): the
-- sync writes it, the administrator never. A channel that comes back is no longer missing.
UPDATE live_channels
SET name = @name, tvg_id = @tvg_id, tvg_name = @tvg_name, group_title = @group_title, logo_url_enc = @logo_url_enc,
    http_user_agent = @http_user_agent, http_referrer = @http_referrer, stream_url_enc = @stream_url_enc,
    unplayable = @unplayable, missing_since = NULL,
    logo_state = CASE WHEN CAST(@logo_changed AS INTEGER) = 1 THEN 'none' ELSE logo_state END
WHERE id = @id;

-- name: MarkLiveChannelsMissing :exec
UPDATE live_channels
SET missing_since = @now
WHERE live_channels.missing_since IS NULL AND live_channels.id IN (sqlc.slice('ids'));

-- name: DeleteLiveChannelsMissingBefore :execrows
-- Channels missing in their source for 14 days are removed (9.3).
DELETE FROM live_channels WHERE missing_since IS NOT NULL AND missing_since < @before;

-- name: SetLiveSourceSync :exec
UPDATE live_sources SET sync_at = @sync_at, sync_result = @sync_result WHERE id = @id;

-- name: DismissLiveSyncReport :execrows
-- Closes the report of the last sync (dismissLiveSyncReport); 0 rows: no such source.
UPDATE live_sources SET sync_report = NULL WHERE id = @id;
