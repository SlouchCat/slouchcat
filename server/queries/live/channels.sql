-- The administration of channels and the settings of live TV (concept 31 package 3, sections
-- 9.3 and 11.6).

-- name: ListLiveAdminChannels :many
-- Every channel, or those of one source (source_id 0: all), or one channel (id 0: all), by number.
-- Package 14.4: with the group of the source of its entry (none for a single address), the values
-- derived from the name as the entry stores them (derived 0 = not yet, the server derives them), when
-- it came into the offer and the state of its logo as getLiveUnderway counts it: pending only for a
-- logo the logo job will fetch (switched on and listed), else a logo not fetched yet is none.
SELECT c.id, c.source_id, c.name, c.own_name, c.number, c.group_title, c.enabled, c.keep_warm,
       c.unplayable, c.missing_since, c.epg_mode, c.epg_source_id, c.epg_channel_id, c.formats,
       c.created_at, c.entry_id,
       CAST(CASE WHEN c.logo_url_enc IS NULL THEN 'none'
                 WHEN c.logo_state IN ('none', 'pending') AND c.enabled = 1 AND c.missing_since IS NULL THEN 'pending'
                 WHEN c.logo_state IN ('none', 'pending') THEN 'none'
                 ELSE c.logo_state END AS TEXT) AS logo,
       CAST(coalesce(e.source_group_id, 0) AS INTEGER) AS source_group_id,
       CAST(coalesce(sg.title, '') AS TEXT) AS source_group_title,
       CAST(coalesce(sg.chosen, 0) AS INTEGER) AS source_group_chosen,
       CAST(coalesce(e.prefix, '') AS TEXT) AS entry_prefix,
       CAST(coalesce(e.quality, '') AS TEXT) AS entry_quality,
       CAST(coalesce(e.backup, 0) AS INTEGER) AS entry_backup,
       CAST(coalesce(e.derived, 0) AS INTEGER) AS entry_derived
FROM live_channels AS c
LEFT JOIN live_source_entries AS e ON e.id = c.entry_id
LEFT JOIN live_source_groups AS sg ON sg.id = e.source_group_id
WHERE (c.source_id = @source_id OR @source_id = 0) AND (c.id = @id OR @id = 0)
ORDER BY c.number IS NULL, c.number, c.id;

-- name: ListLiveOutsideEntries :many
-- The entries of the channel lists outside the offer with the texts the search of the administration
-- reads (searchLiveAdminChannels, "Nicht im Angebot, aber in der Senderliste"), by source.
SELECT e.source_id, s.name AS source_name, e.name, e.kept_own_name, g.title
FROM live_source_entries AS e
JOIN live_source_groups AS g ON g.id = e.source_group_id
JOIN live_sources AS s ON s.id = e.source_id
WHERE NOT EXISTS (SELECT 1 FROM live_channels AS c WHERE c.entry_id = e.id)
ORDER BY e.source_id, e.id;

-- name: ClearLiveChannelNumbers :exec
-- First half of numbering channels anew (updateLiveChannels numberFrom): their numbers become free,
-- so the caller can give them consecutive numbers in the same transaction.
UPDATE live_channels SET number = NULL WHERE live_channels.id IN (sqlc.slice('ids'));

-- name: SetLiveChannelNumber :exec
UPDATE live_channels SET number = @number WHERE id = @id;

-- name: LiveChannelWithNumber :one
-- The channel that has a number, 0 when none has it.
SELECT CAST(coalesce((SELECT id FROM live_channels WHERE number = @number), 0) AS INTEGER) AS id;

-- name: UpdateLiveChannelAdmin :execrows
-- The groups are live_channel_groups; group_title stays the value of the source (plan k31-paket-10, D3).
UPDATE live_channels
SET own_name = @own_name, number = @number, enabled = @enabled, keep_warm = @keep_warm
WHERE id = @id;

-- name: UpdateLiveChannelsEnabled :execrows
UPDATE live_channels
SET enabled = @enabled
WHERE live_channels.id IN (sqlc.slice('ids'));

-- name: UpdateLiveChannelsKeepWarm :execrows
UPDATE live_channels
SET keep_warm = @keep_warm
WHERE live_channels.id IN (sqlc.slice('ids'));

-- name: SetLiveChannelUnplayable :exec
-- A reception found the channel encrypted (B.14); a sync keeps it.
UPDATE live_channels
SET unplayable = @unplayable
WHERE id = @id;

-- name: SetLiveChannelFormats :exec
-- The formats a reception learned from the programme tables (plan B.23, a JSON array of the
-- contract's names); a sync keeps them.
UPDATE live_channels
SET formats = @formats
WHERE id = @id;

-- name: ListLiveSettings :many
SELECT key, value FROM settings WHERE key LIKE 'live.%';

-- name: SetLiveSetting :exec
INSERT INTO settings (key, value, updated_at) VALUES (@key, @value, @now)
ON CONFLICT (key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at;

-- name: ListLiveKeptWarm :many
-- The channels kept warm, for the check of a bulk change inside its write.
SELECT id FROM live_channels WHERE keep_warm = 1;
