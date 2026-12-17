-- The sync of a list or an Xtream login against the channel list of its source, package 14.2 of
-- concept 31 (package store/liveq, plan section 20.3.4, ADR 0061). The sync writes every entry to
-- live_source_entries and brings only new entries of chosen groups into the offer (offer.go). Addresses
-- are stored encrypted; the queries never decrypt. Times are Unix milliseconds. Keep these comments
-- ASCII: sqlc counts bytes.

-- name: ListLiveSourceEntriesForSync :many
-- The entries of one source with their channel in the offer (channel_id NULL when there is none), by
-- their stable key; the index (source_id, source_key) serves it.
SELECT e.id, e.source_key, e.source_group_id, e.name, e.tvg_id, e.tvg_name, e.list_number, e.logo_url_enc,
       e.http_user_agent, e.http_referrer, e.stream_url_enc, e.drm, e.missing_since,
       c.id AS channel_id, c.unplayable AS channel_unplayable
FROM live_source_entries AS e
LEFT JOIN live_channels AS c ON c.entry_id = e.id
WHERE e.source_id = @source_id;

-- name: ListLiveSourceGroupsForSync :many
-- The groups of one source with the count of their entries and of those in the offer (a group that
-- is not chosen and has some is partly marked, "teils markiert").
SELECT g.id, g.title, g.chosen, g.group_id, g.group_name,
       CAST((SELECT count(*) FROM live_source_entries AS e WHERE e.source_group_id = g.id) AS INTEGER) AS entries,
       CAST((SELECT count(*) FROM live_source_entries AS e JOIN live_channels AS c ON c.entry_id = e.id
             WHERE e.source_group_id = g.id) AS INTEGER) AS offered
FROM live_source_groups AS g
WHERE g.source_id = @source_id
ORDER BY g.id;

-- name: InsertLiveSourceGroup :one
-- A group the source names for the first time: "neu" after a later sync, chosen only when the source
-- is created with "Alles uebernehmen" (then group_name is the suggested name of its viewers' group).
INSERT INTO live_source_groups (source_id, title, prefix, chosen, is_new, group_name, created_at)
VALUES (@source_id, @title, @prefix, @chosen, @is_new, @group_name, @now)
RETURNING id;

-- name: InsertLiveSourceEntry :one
-- A new entry of the list with the values of the source and what is derived from its name.
INSERT INTO live_source_entries (source_id, source_key, source_group_id, name, tvg_id, tvg_name, list_number,
                                 logo_url_enc, http_user_agent, http_referrer, stream_url_enc, drm,
                                 prefix, quality, backup, derived, is_new, created_at)
VALUES (@source_id, @source_key, @source_group_id, @name, @tvg_id, @tvg_name, @list_number,
        @logo_url_enc, @http_user_agent, @http_referrer, @stream_url_enc, @drm,
        @prefix, @quality, @backup, @derived, @is_new, @now)
RETURNING id;

-- name: UpdateLiveSourceEntry :exec
-- A known entry takes the values of the source and is no longer missing; "neu", the kept values and
-- whether it is in the offer stay.
UPDATE live_source_entries
SET source_group_id = @source_group_id, name = @name, tvg_id = @tvg_id, tvg_name = @tvg_name, list_number = @list_number,
    logo_url_enc = @logo_url_enc, http_user_agent = @http_user_agent, http_referrer = @http_referrer,
    stream_url_enc = @stream_url_enc, drm = @drm, prefix = @prefix, quality = @quality, backup = @backup,
    derived = @derived, missing_since = NULL
WHERE id = @id;

-- name: DeleteLiveSourceGroupsMissingBefore :execrows
-- A group of a source whose every entry is missing since before the time goes with its entries and
-- their channels (9.3; source_group_id and entry_id cascade). A group without any entry stays: only
-- groups whose entries went missing go here (a group a sync emptied goes by DeleteEmptyLiveSourceGroups).
DELETE FROM live_source_groups
WHERE EXISTS (SELECT 1 FROM live_source_entries AS e WHERE e.source_group_id = live_source_groups.id)
  AND NOT EXISTS (SELECT 1 FROM live_source_entries AS e WHERE e.source_group_id = live_source_groups.id
                  AND (e.missing_since IS NULL OR e.missing_since >= @before));

-- name: DeleteEmptyLiveSourceGroups :execrows
-- Groups of a source that had entries before a sync and have none after it (the source moved them
-- to other groups).
DELETE FROM live_source_groups
WHERE live_source_groups.id IN (sqlc.slice('ids'))
  AND NOT EXISTS (SELECT 1 FROM live_source_entries AS e WHERE e.source_group_id = live_source_groups.id);

-- name: FinishLiveSourceSync :exec
-- The end of a sync that read the list: list_version counts a change of the entries; the report of a
-- sync replaces the last one (NULL keeps it: the first read when a source is created writes none).
UPDATE live_sources
SET list_version = list_version + CAST(@changed AS INTEGER),
    sync_report = coalesce(sqlc.narg('report'), sync_report)
WHERE id = @id;
