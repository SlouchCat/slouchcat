-- Check query of epg.db (package store/epgq, concept 28, 07-datenmodell.md 3.7). It proves that
-- sqlc reads the schema in epgschema/epg.sql and is used by the tests of package store only. The
-- queries of the import, the mapping and the guide come with package live/epg, in files of their
-- own in this directory.

-- name: CountSourceProgrammes :one
SELECT count(*) FROM epg_programmes p
JOIN epg_channels c ON c.id = p.epg_channel_id
WHERE c.source_id = @source_id;
