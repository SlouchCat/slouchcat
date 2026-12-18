-- The channel list of a source in the administration, package 14.3 of concept 31 (package store/liveq,
-- plan section 20.3.5, ADR 0061): reading the list for the draft, taking it over, taking channels out
-- of the offer and the strip "Unterwegs". Addresses stay encrypted; nothing here decrypts. Times are
-- Unix milliseconds. Keep these comments ASCII: sqlc counts bytes.

-- name: GetLiveSourceListHead :one
-- The kind of a source (only lists and Xtream logins have a channel list) and the version of its list.
SELECT kind, list_version FROM live_sources WHERE id = @id;

-- name: BumpLiveSourceListVersion :exec
UPDATE live_sources SET list_version = list_version + 1 WHERE id = @id;

-- name: ListLiveSourceListGroups :many
-- The groups of the list of one source with the current name of their target.
SELECT sg.id, sg.title, sg.prefix, sg.chosen, sg.is_new, sg.group_id, sg.group_name,
       CAST(coalesce(g.name, '') AS TEXT) AS target_name
FROM live_source_groups AS sg
LEFT JOIN live_groups AS g ON g.id = sg.group_id
WHERE sg.source_id = @source_id
ORDER BY sg.id;

-- name: ListLiveSourceListEntries :many
-- The compact values of every entry of one source for the list in memory: by group, then entry
-- (the order of the numbers of "Uebernehmen"); the channel of an entry in the offer with its own
-- name and the names of its groups for the search.
SELECT e.id, e.source_group_id, e.name, e.prefix, e.quality, e.backup, e.is_new,
       CAST(e.missing_since IS NOT NULL AS INTEGER) AS missing,
       CAST(e.logo_url_enc IS NOT NULL AS INTEGER) AS source_logo,
       CAST(coalesce(e.tvg_id, '') <> '' AS INTEGER) AS has_tvg_id,
       CAST(coalesce(c.id, 0) AS INTEGER) AS channel_id,
       CAST(coalesce(c.number, 0) AS INTEGER) AS number,
       CAST(coalesce(c.own_name, '') AS TEXT) AS own_name,
       CAST(coalesce((SELECT group_concat(g.name, ' ') FROM live_channel_groups AS cg
                      JOIN live_groups AS g ON g.id = cg.group_id WHERE cg.channel_id = c.id), '') AS TEXT) AS group_names
FROM live_source_entries AS e
LEFT JOIN live_channels AS c ON c.entry_id = e.id
WHERE e.source_id = @source_id
ORDER BY e.source_group_id, e.id;

-- name: ListLiveSourceEntriesForOffer :many
-- The values of entries of one source that come into the offer (offerEntries).
SELECT e.id, e.source_key, e.name, e.tvg_id, e.tvg_name, e.list_number, e.logo_url_enc, e.http_user_agent,
       e.http_referrer, e.stream_url_enc, e.drm, sg.title AS group_title
FROM live_source_entries AS e
JOIN live_source_groups AS sg ON sg.id = e.source_group_id
WHERE e.source_id = @source_id AND e.id IN (sqlc.slice('ids'));

-- name: SetLiveSourceGroupChosen :exec
UPDATE live_source_groups SET chosen = @chosen WHERE id = @id AND source_id = @source_id;

-- name: RestoreLiveKeptValues :exec
-- Channels that came back into the offer take the own name and the mapping by hand their entry kept
-- when they left it (20.3.2).
UPDATE live_channels
SET own_name = (SELECT e.kept_own_name FROM live_source_entries AS e WHERE e.id = live_channels.entry_id),
    epg_mode = CASE WHEN (SELECT e.kept_epg_source_id FROM live_source_entries AS e WHERE e.id = live_channels.entry_id) IS NOT NULL
                    THEN 'manual' ELSE epg_mode END,
    epg_channel_id = CASE WHEN (SELECT e.kept_epg_source_id FROM live_source_entries AS e WHERE e.id = live_channels.entry_id) IS NOT NULL
                          THEN (SELECT e.kept_epg_channel_id FROM live_source_entries AS e WHERE e.id = live_channels.entry_id)
                          ELSE epg_channel_id END,
    epg_source_id = coalesce((SELECT e.kept_epg_source_id FROM live_source_entries AS e WHERE e.id = live_channels.entry_id), epg_source_id)
WHERE entry_id IN (SELECT e.id FROM live_source_entries AS e WHERE e.id IN (sqlc.slice('entry_ids')));

-- name: ClearLiveOfferedEntries :exec
-- Entries that came into the offer: not new any more, nothing kept (it is on the channel again).
UPDATE live_source_entries
SET is_new = 0, kept_own_name = NULL, kept_epg_source_id = NULL, kept_epg_channel_id = NULL
WHERE id IN (sqlc.slice('ids'));

-- name: ClearLiveSourceEntriesNew :execrows
-- "Nicht mehr als neu zeigen" for entries of one source.
UPDATE live_source_entries SET is_new = 0
WHERE live_source_entries.source_id = @source_id AND live_source_entries.is_new = 1 AND live_source_entries.id IN (sqlc.slice('ids'));

-- name: ClearLiveSourceGroupsNew :exec
-- A group of a source is new until it has no new entry or one of its entries is in the offer (20.3.5).
UPDATE live_source_groups SET is_new = 0
WHERE live_source_groups.source_id = @source_id AND live_source_groups.is_new = 1
  AND (NOT EXISTS (SELECT 1 FROM live_source_entries AS e WHERE e.source_group_id = live_source_groups.id AND e.is_new = 1)
       OR EXISTS (SELECT 1 FROM live_source_entries AS e JOIN live_channels AS c ON c.entry_id = e.id
                  WHERE e.source_group_id = live_source_groups.id));

-- name: ListLiveTakeOutChannels :many
-- Channels to take out of the offer (or to name in the facts of a dry run), with their entry and the
-- group of the source; entry_id 0 is the channel of a single address, which has no channel list.
SELECT c.id, c.source_id, s.name AS source_name, CAST(coalesce(c.entry_id, 0) AS INTEGER) AS entry_id,
       c.number, c.own_name, c.keep_warm, c.epg_mode, c.epg_source_id,
       CAST(coalesce(e.source_group_id, 0) AS INTEGER) AS source_group_id,
       CAST(coalesce(sg.chosen, 0) AS INTEGER) AS chosen,
       CAST(coalesce(sg.title, '') AS TEXT) AS source_group_title
FROM live_channels AS c
JOIN live_sources AS s ON s.id = c.source_id
LEFT JOIN live_source_entries AS e ON e.id = c.entry_id
LEFT JOIN live_source_groups AS sg ON sg.id = e.source_group_id
WHERE c.id IN (sqlc.slice('ids'));

-- name: KeepLiveEntryValues :exec
-- What stays on the entry when its channel leaves the offer: the own name and a mapping by hand to a
-- programme source (epg_mode manual with a source; "Keine" by hand is not kept).
UPDATE live_source_entries
SET kept_own_name = (SELECT c.own_name FROM live_channels AS c WHERE c.entry_id = live_source_entries.id),
    kept_epg_source_id = (SELECT CASE WHEN c.epg_mode = 'manual' THEN c.epg_source_id END
                          FROM live_channels AS c WHERE c.entry_id = live_source_entries.id),
    kept_epg_channel_id = (SELECT CASE WHEN c.epg_mode = 'manual' AND c.epg_source_id IS NOT NULL THEN c.epg_channel_id END
                           FROM live_channels AS c WHERE c.entry_id = live_source_entries.id)
WHERE id IN (SELECT c.entry_id FROM live_channels AS c WHERE c.id IN (sqlc.slice('ids')) AND c.entry_id IS NOT NULL);

-- name: ListLiveGroupsOfChannels :many
SELECT DISTINCT group_id FROM live_channel_groups WHERE channel_id IN (sqlc.slice('ids'));

-- name: DeleteLiveOfferedChannels :execrows
-- Channels leave the offer; groups, favourites and the place in groups go with them (ON DELETE
-- CASCADE). The channel of a single address stays: it goes only with its source.
DELETE FROM live_channels WHERE id IN (sqlc.slice('ids')) AND entry_id IS NOT NULL;

-- name: ListLiveEmptySourceGroups :many
-- Of the given groups, those that came from a source and hold no channel any more.
SELECT g.id, g.name FROM live_groups AS g
WHERE g.origin_source_id IS NOT NULL AND g.id IN (sqlc.slice('ids'))
  AND NOT EXISTS (SELECT 1 FROM live_channel_groups AS cg WHERE cg.group_id = g.id)
ORDER BY g.position, g.id;

-- name: KeepLiveSourceGroupTargetNames :exec
-- Before groups are deleted, the groups of sources that target them keep their name, so a later
-- sync makes them again (9.3).
UPDATE live_source_groups
SET group_name = (SELECT g.name FROM live_groups AS g WHERE g.id = live_source_groups.group_id)
WHERE group_id IN (SELECT g.id FROM live_groups AS g WHERE g.id IN (sqlc.slice('ids')));

-- name: ListLiveChannelGroupFacts :many
-- The groups of channels with their origin and how many channels each holds, for the facts of a
-- take-out. The members are counted once per group over its index rows, not once per channel and
-- group (reasoning, not measured: a take-out of 24 000 channels of one group would count that group
-- 24 000 times).
WITH cg AS (
    SELECT c.channel_id, c.group_id FROM live_channel_groups AS c WHERE c.channel_id IN (sqlc.slice('ids'))
), members AS (
    SELECT x.group_id, count(*) AS n FROM live_channel_groups AS x
    WHERE x.group_id IN (SELECT cg.group_id FROM cg) GROUP BY x.group_id
)
SELECT cg.channel_id, g.id, g.name, g.origin_source_id, CAST(m.n AS INTEGER) AS members
FROM cg
JOIN live_groups AS g ON g.id = cg.group_id
JOIN members AS m ON m.group_id = g.id
ORDER BY g.position, g.id;

-- name: ListLiveFavoritesOfChannels :many
SELECT channel_id, profile_id FROM live_favorites WHERE channel_id IN (sqlc.slice('ids'));

-- name: CountLiveSourceChannels :one
SELECT count(*) FROM live_channels WHERE source_id = @source_id;

-- name: ListLiveSourceChannelGroupCounts :many
-- The groups that hold channels of one source, with how many, in the order of the administration.
SELECT g.id, g.name, count(*) AS channels
FROM live_channels AS c
JOIN live_channel_groups AS cg ON cg.channel_id = c.id
JOIN live_groups AS g ON g.id = cg.group_id
WHERE c.source_id = @source_id
GROUP BY g.id
ORDER BY g.position, g.id;

-- name: GetLiveNewestChannelTime :one
-- "Unterwegs": the time of the newest channels (one "Uebernehmen" writes all of its channels with
-- one time), 0 without channels.
SELECT CAST(coalesce(max(created_at), 0) AS INTEGER) FROM live_channels;

-- name: CountLiveLogosSince :many
-- The logos of the channels made at one time: ok, pending (not fetched yet or being fetched, only
-- where the logo job fetches it: switched on and listed, as ListLiveLogosDue), failed, none (the
-- source names no logo, or the channel is switched off or missing and its logo not fetched yet).
SELECT CAST(CASE WHEN logo_url_enc IS NULL THEN 'none'
                 WHEN logo_state IN ('none', 'pending') AND enabled = 1 AND missing_since IS NULL THEN 'pending'
                 WHEN logo_state IN ('none', 'pending') THEN 'none'
                 ELSE logo_state END AS TEXT) AS logo,
       count(*) AS channels
FROM live_channels
WHERE created_at = @created_at
GROUP BY 1;

-- name: CountLiveLogosOutstanding :one
-- The logos the logo job still has to fetch for the whole offer.
SELECT count(*) FROM live_channels
WHERE logo_url_enc IS NOT NULL AND enabled = 1 AND missing_since IS NULL AND logo_state IN ('none', 'pending');

-- name: ListLiveSourcesMissingBefore :many
-- The sources whose entries or channels deleteMissing removes (missing since before the time; a
-- group of a source goes only with entries of it), so their list_version goes up.
SELECT e.source_id FROM live_source_entries AS e WHERE e.missing_since IS NOT NULL AND e.missing_since < @before
UNION
SELECT c.source_id FROM live_channels AS c WHERE c.missing_since IS NOT NULL AND c.missing_since < @before
ORDER BY 1;
